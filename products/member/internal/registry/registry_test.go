package registry_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/registry"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

const (
	owner    = int64(1)
	stranger = int64(66)
	chat     = int64(-100)
)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

type fakeTG struct {
	mu     sync.Mutex
	left   []int64
	links  int
	self   tg.ChatMember
	selfEr error
}

func (f *fakeTG) GetChatMember(context.Context, int64, int64) (tg.ChatMember, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.self, f.selfEr
}
func (f *fakeTG) GetChat(_ context.Context, ref string) (tg.Chat, error) {
	return tg.Chat{ID: chat, Title: "Renamed", Username: "ren_chan"}, nil
}
func (f *fakeTG) LeaveChat(_ context.Context, c int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.left = append(f.left, c)
	return nil
}
func (f *fakeTG) CreateChatInviteLink(context.Context, int64, tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.links++
	return tg.ChatInviteLink{InviteLink: "https://t.me/+abc"}, nil
}

type note struct {
	to   int64
	text string
}
type notes struct {
	mu  sync.Mutex
	all []note
}

func (n *notes) Notify(_ context.Context, to int64, text string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.all = append(n.all, note{to, text})
}
func (n *notes) to(id int64) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []string
	for _, x := range n.all {
		if x.to == id {
			out = append(out, x.text)
		}
	}
	return out
}

type rig struct {
	reg *registry.Registry
	st  *store.Store
	tg  *fakeTG
	out *notes
}

func setup(t *testing.T) *rig {
	t.Helper()
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_R")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	ctx := context.Background()
	_ = st.EnsureOwner(ctx, owner)
	_, _ = st.ChangeAdmin(ctx, owner, 2, &admin.Perms{Channels: true})
	r := &rig{st: st, tg: &fakeTG{}, out: &notes{}}
	r.reg = registry.New(r.tg, st, r.out, 999, func() time.Time { return t0 }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return r
}

func promoted(by int64, status string, invite bool) tg.ChatMemberUpdated {
	return tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat, Type: "channel", Title: "News"}, From: tg.User{ID: by},
		NewChatMember: tg.ChatMember{Status: status, CanInviteUsers: invite}}
}

// M3
func TestAChannelIsRegisteredOnlyWhenAnAdminOfThisBotPromotedTheBot(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.reg.OnMyChatMember(ctx, promoted(stranger, "administrator", true))
	if _, err := r.st.Channel(ctx, chat); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("a stranger's channel was recorded", err)
	}
	if len(r.tg.left) != 1 || r.tg.left[0] != chat {
		t.Fatal("the bot did not leave", r.tg.left)
	}
	if len(r.out.all) != 0 {
		t.Fatal("told someone about a stranger's channel")
	}

	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", true))
	c, err := r.st.Channel(ctx, chat)
	if err != nil || !c.OK() || c.AddedBy != 2 || c.Title != "News" || !c.AcceptRequests {
		t.Fatal(c, err)
	}
	if len(r.tg.left) != 1 {
		t.Fatal("left a channel it was allowed in")
	}
	if got := r.out.to(2); len(got) != 1 || !strings.Contains(got[0], "News") {
		t.Fatal(got)
	}
	if r.tg.links != 1 {
		t.Fatal("no invite link for a private channel")
	}
}

// M3
func TestAPlainMemberAddedByAnAdminIsNotRegisteredYet(t *testing.T) {
	r := setup(t)
	r.reg.OnMyChatMember(context.Background(), promoted(2, "member", false))
	if _, err := r.st.Channel(context.Background(), chat); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	if len(r.tg.left) != 0 {
		t.Fatal("left a chat an admin put it in")
	}
}

func TestAPublicChannelNeedsNoInviteLink(t *testing.T) {
	r := setup(t)
	u := promoted(2, "administrator", true)
	u.Chat.Username = "pub_news"
	r.reg.OnMyChatMember(context.Background(), u)
	if r.tg.links != 0 {
		t.Fatal("made a link for a public channel")
	}
}

// M4
func TestLosingAdminTellsTheOwnerOnceAndRecoveryOnce(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", true))
	base := len(r.out.to(owner))

	r.reg.OnMyChatMember(ctx, promoted(2, "member", false))
	r.reg.OnMyChatMember(ctx, promoted(2, "member", false)) // the same news again
	if c, _ := r.st.Channel(ctx, chat); c.OK() || c.Reason != "not_admin" {
		t.Fatal(c)
	}
	if got := r.out.to(owner); len(got)-base != 1 || !strings.Contains(got[len(got)-1], "News") {
		t.Fatal("the owner must get exactly one loss message", got)
	}
	if got := r.out.to(2); len(got) != 2 { // registered + lost
		t.Fatal("the person who added it must hear too", got)
	}

	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", true))
	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", true))
	if c, _ := r.st.Channel(ctx, chat); !c.OK() {
		t.Fatal(c)
	}
	if got := r.out.to(owner); len(got)-base != 2 {
		t.Fatal("one recovery message expected", got)
	}
}

// M4
func TestLosingTheInviteRightCountsAsALoss(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", true))
	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", false))
	if c, _ := r.st.Channel(ctx, chat); c.OK() || c.Reason != "no_invite_right" {
		t.Fatal(c)
	}
}

func TestNoticesCanBeSwitchedOff(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", true))
	_ = r.st.SetSetting(ctx, settings.KeyNotify, "0")
	before := len(r.out.all)
	r.reg.OnMyChatMember(ctx, promoted(2, "kicked", false))
	if len(r.out.all) != before {
		t.Fatal("a notice was sent although they are off")
	}
}

func TestAPrivateChatEventIsIgnored(t *testing.T) {
	r := setup(t)
	u := promoted(2, "kicked", false)
	u.Chat = tg.Chat{ID: 5, Type: "private"}
	r.reg.OnMyChatMember(context.Background(), u)
	if cs, _ := r.st.Channels(context.Background()); len(cs) != 0 || len(r.tg.left) != 0 {
		t.Fatal("a user blocking the bot became a channel event")
	}
}

func TestRecheckFollowsWhatTelegramSaysAboutTheBotItself(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.reg.OnMyChatMember(ctx, promoted(2, "administrator", true))

	r.tg.self = tg.ChatMember{Status: "administrator", CanInviteUsers: true}
	c, err := r.reg.Recheck(ctx, chat)
	if err != nil || !c.OK() || c.Title != "Renamed" || c.Username != "ren_chan" {
		t.Fatal(c, err)
	}
	r.tg.selfEr = &tg.APIError{Code: 403, Description: "Forbidden: bot was kicked from the channel chat"}
	if c, err = r.reg.Recheck(ctx, chat); err != nil || c.OK() || c.Reason != "removed" {
		t.Fatal(c, err)
	}
	r.tg.selfEr = errors.New("network down")
	if c, err = r.reg.Recheck(ctx, chat); err == nil {
		t.Fatal("a Telegram that did not answer must be an error, not a state", c)
	}
	if c, _ = r.st.Channel(ctx, chat); c.Reason != "removed" {
		t.Fatal("an unanswered re-check changed the state", c)
	}
	if _, err = r.reg.Recheck(ctx, -999); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
}
