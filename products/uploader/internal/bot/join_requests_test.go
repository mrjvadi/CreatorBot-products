package bot_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
)

const (
	privateChat = int64(-600)
	requestLink = "https://t.me/+request"
)

// reqTG is a Telegram with private chats whose invite rights can be set.
type reqTG struct {
	*lockTG
	noInvite bool
	made     []tg.InviteLinkOpts
}

func (f *reqTG) GetChatMember(ctx context.Context, chat, who int64) (tg.ChatMember, error) {
	m, err := f.fakeTG.GetChatMember(ctx, chat, who)
	if who == botID && err == nil {
		m.CanInviteUsers = !f.noInvite
	}
	return m, err
}

func (f *reqTG) CreateChatInviteLink(_ context.Context, _ int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	f.made = append(f.made, o)
	return tg.ChatInviteLink{InviteLink: requestLink}, nil
}

// setupRequests is a lock on a private chat, with a way to switch it.
func setupRequests(t *testing.T) (*rig, *reqTG, forcejoin.Lock) {
	t.Helper()
	r, lt := setupLocks(t)
	empty := func() {
		conn, err := pgx.Connect(context.Background(), os.Getenv("UPLOADER_TEST_OWNER_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(context.Background(), `select set_config('uploader.instance', 'inst_bot', false)`); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(context.Background(), `delete from lock_join_requests`); err != nil {
			t.Fatal(err)
		}
	}
	empty()
	t.Cleanup(empty)
	rt := &reqTG{lockTG: lt}
	lt.chats[itoa(privateChat)] = tg.Chat{ID: privateChat, Type: "channel", Title: "Private"}
	r.tg.members[privateChat] = map[int64]string{botID: "administrator"}
	b, err := bot.New(rt, r.st, r.sp, r.mem, bot.Config{BotID: botID, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	l, err := r.st.UpsertLock(context.Background(), forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: privateChat, Title: "Private", MemberCap: 5})
	if err != nil {
		t.Fatal(err)
	}
	return r, rt, l
}

func (r *rig) switchRequests(t *testing.T, l forcejoin.Lock) forcejoin.Lock {
	t.Helper()
	r.press(owner, "gl:jr:"+itoa(l.ID))
	out, err := r.st.Lock(context.Background(), l.ID)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (r *rig) joinRequest(chat, who int64) {
	r.bot.Handle(context.Background(), tg.Update{ChatJoinRequest: &tg.ChatJoinRequest{
		Chat: tg.Chat{ID: chat, Type: "channel"}, From: tg.User{ID: who}, Date: time.Now().Unix(),
	}})
}

// got asks for the code and reports how many files arrived.
func (r *rig) got(who int64) int {
	before := len(r.tg.files())
	r.say(who, "/start "+secretSlug)
	return len(r.tg.files()) - before
}

func (r *rig) requestsPending(t *testing.T) int {
	t.Helper()
	n, err := r.st.JoinRequestCounts(context.Background(), []int64{privateChat})
	if err != nil {
		t.Fatal(err)
	}
	return n[privateChat]
}

func hasURL(kb *tg.InlineKeyboardMarkup, url string) bool {
	if kb == nil {
		return false
	}
	for _, row := range kb.InlineKeyboard {
		for _, b := range row {
			if b.URL == url {
				return true
			}
		}
	}
	return false
}

func TestAJoinRequestPassesTheLockAndIsNeverCountedAsAJoin(t *testing.T) {
	r, rt, l := setupRequests(t)
	r.secretCode(t, nil)
	r.joinRequest(privateChat, user) // switch still off: not stored
	if r.requestsPending(t) != 0 {
		t.Fatal("a request was stored with the switch off")
	}
	l = r.switchRequests(t, l)
	if !l.JoinRequest || l.RequestURL != requestLink || len(rt.made) != 1 || !rt.made[0].CreatesJoinRequest {
		t.Fatalf("switch: %+v %+v", l, rt.made)
	}
	if r.got(user) != 0 {
		t.Fatal("passed with no request")
	}
	if !hasURL(r.tg.last().kb, requestLink) {
		t.Fatalf("the join button is not the request link: %+v", r.tg.last().kb)
	}
	r.joinRequest(privateChat, user)
	if r.got(user) != 1 {
		t.Fatalf("a stored request did not pass: %q", r.tg.last().text)
	}
	joins, err := r.st.LockJoins(context.Background())
	if err != nil || joins[l.ID] != 0 || r.requestsPending(t) != 1 {
		t.Fatalf("joins %v pending %d err %v", joins, r.requestsPending(t), err)
	}
	if r.got(43) != 0 {
		t.Fatal("someone else's request passed another person")
	}
}

func TestARequestIsForgottenWhenThePersonLeavesOrIsBanned(t *testing.T) {
	r, _, l := setupRequests(t)
	r.secretCode(t, nil)
	r.switchRequests(t, l)
	chat := tg.Chat{ID: privateChat, Type: "channel"}

	r.joinRequest(privateChat, user)
	r.chatMember(chat, user, "left", "member") // approved
	r.chatMember(chat, user, "member", "left")
	if r.got(user) != 0 {
		t.Fatal("passed after leaving")
	}

	r.joinRequest(privateChat, 43)
	r.chatMember(chat, 43, "left", "kicked") // banned without ever joining
	if r.got(43) != 0 {
		t.Fatal("passed after a ban")
	}

	// A missed leave: seen inside once, then not.
	r.joinRequest(privateChat, 44)
	r.tg.members[privateChat][44] = "member"
	if r.got(44) != 1 {
		t.Fatal("a member was refused")
	}
	r.tg.members[privateChat][44] = "left"
	if r.got(44) != 0 {
		t.Fatal("passed after a check found them gone")
	}
}

func TestWhenMembershipCannotBeReadOnlyARequestPasses(t *testing.T) {
	r, _, l := setupRequests(t)
	r.secretCode(t, nil)
	r.switchRequests(t, l)
	r.joinRequest(privateChat, user)
	r.tg.blind[privateChat] = true
	if r.got(43) != 0 {
		t.Fatal("passed with neither a row nor an answer")
	}
	if r.got(user) != 1 {
		t.Fatal("a stored request did not pass")
	}
	if err := r.st.MarkRequestJoined(context.Background(), privateChat, user); err != nil {
		t.Fatal(err)
	}
	if r.got(user) != 0 {
		t.Fatal("someone who had joined passed although it cannot be read whether they left")
	}
}

func TestARequestNeverPassesAPlatformSponsorsChat(t *testing.T) {
	r, _, l := setupRequests(t)
	r.secretCode(t, nil)
	r.switchRequests(t, l)
	r.joinRequest(privateChat, user)
	r.sp.slots = []sponsor.Slot{{ChatID: privateChat, Title: "S", JoinURL: "https://t.me/+sponsor"}}
	if r.got(user) != 0 {
		t.Fatal("a paid sponsor seat was passed by a request")
	}
}

func TestTheRequestSwitchIsRefusedWhereTelegramWouldSendNothing(t *testing.T) {
	for name, c := range map[string]struct {
		spoil func(*rig, *reqTG)
		says  string
	}{
		"public chat": {func(_ *rig, f *reqTG) {
			f.chats[itoa(privateChat)] = tg.Chat{ID: privateChat, Type: "channel", Username: "pub"}
		}, "عمومی"},
		"not admin":      {func(r *rig, _ *reqTG) { r.tg.members[privateChat][botID] = "member" }, "ادمین"},
		"may not invite": {func(_ *rig, f *reqTG) { f.noInvite = true }, "افزودن عضو"},
	} {
		t.Run(name, func(t *testing.T) {
			r, rt, l := setupRequests(t)
			c.spoil(r, rt)
			if r.switchRequests(t, l).JoinRequest || len(rt.made) != 0 {
				t.Fatal("switched on")
			}
			a := r.tg.answers[len(r.tg.answers)-1]
			if !a.alert || !strings.Contains(a.text, c.says) {
				t.Fatalf("answer %+v", a)
			}
		})
	}
}
