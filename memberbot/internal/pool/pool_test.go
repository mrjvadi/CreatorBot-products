package pool

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/memberbot/internal/checker"
)

// fakeTG answers getChatMember: about the bot itself (user == id) with own,
// about anyone else with "member". It counts the calls.
type fakeTG struct {
	id    int64
	own   tg.ChatMember
	calls atomic.Int64
}

func (f *fakeTG) GetChatMember(_ context.Context, _, user int64) (tg.ChatMember, error) {
	f.calls.Add(1)
	if user == f.id {
		return f.own, nil
	}
	return tg.ChatMember{Status: "member", User: tg.User{ID: user}}, nil
}

type events struct {
	mu  sync.Mutex
	got []memberv1.StandingChanged
}

func (e *events) Publish(_ context.Context, subject string, payload any) error {
	if subject != memberv1.SubjStandingChanged {
		panic("unexpected subject " + subject)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.got = append(e.got, payload.(memberv1.StandingChanged))
	return nil
}

func (e *events) list() []memberv1.StandingChanged {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]memberv1.StandingChanged(nil), e.got...)
}

var epoch = time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)

func newBot(name string, id int64) (*Bot, *fakeTG) {
	f := &fakeTG{id: id, own: tg.ChatMember{Status: "left"}}
	chk := checker.New(f, checker.Config{CallerRate: 1000, CallerBurst: 1000, TGRate: 1000, TGBurst: 1000}, func() time.Time { return epoch }, nil)
	b := NewBot(chk, f)
	b.SetIdentity(id, name)
	return b, f
}

func newPool(bots ...*Bot) (*Pool, *events) {
	ev := &events{}
	return New(bots, ev, func() time.Time { return epoch }, nil), ev
}

func rights(chat int64, status string, invite bool) tg.ChatMemberUpdated {
	return tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat, Type: "channel"}, NewChatMember: tg.ChatMember{Status: status, CanInviteUsers: invite}}
}

func req(chat, user int64) memberv1.CheckRequest {
	return memberv1.CheckRequest{Caller: "ads", ChatID: chat, TelegramID: user}
}

func TestACheckGoesToTheBotThatIsAdminInTheChat(t *testing.T) {
	a, fa := newBot("a_bot", 1)
	b, fb := newBot("b_bot", 2)
	p, _ := newPool(a, b)
	// b was told it is admin; a was told it is not.
	p.Sink(a).OnMyChatMember(rights(-100, "member", false))
	p.Sink(b).OnMyChatMember(rights(-100, "administrator", true))

	res, err := p.Check(context.Background(), req(-100, 42))
	if reply := res.Reply; err != nil || !reply.Member || reply.Unverifiable {
		t.Fatalf("reply=%+v err=%v", reply, err)
	}
	if fa.calls.Load() != 0 || fb.calls.Load() != 1 {
		t.Fatalf("calls a=%d b=%d, want 0 and 1", fa.calls.Load(), fb.calls.Load())
	}
}

func TestAChatNoBotAdministersIsUnverifiableAndTelegramIsNotAsked(t *testing.T) {
	a, fa := newBot("a_bot", 1)
	b, fb := newBot("b_bot", 2)
	p, _ := newPool(a, b)
	p.Sink(a).OnMyChatMember(rights(-100, "member", false))
	p.Sink(b).OnMyChatMember(rights(-100, "left", false))

	res, err := p.Check(context.Background(), req(-100, 42))
	if reply := res.Reply; err != nil || !reply.Unverifiable || reply.Member {
		t.Fatalf("reply=%+v err=%v", reply, err)
	}
	if fa.calls.Load()+fb.calls.Load() != 0 {
		t.Fatal("Telegram was asked about a chat the pool cannot see")
	}
}

func TestChecksAreSpreadOverAdminBotsByLoad(t *testing.T) {
	a, fa := newBot("a_bot", 1)
	b, fb := newBot("b_bot", 2)
	p, _ := newPool(a, b)
	p.Sink(a).OnMyChatMember(rights(-100, "administrator", true))
	p.Sink(b).OnMyChatMember(rights(-100, "administrator", true))
	for range 5 {
		a.load.add(epoch) // a is already busier
	}

	for user := int64(10); user < 14; user++ {
		if _, err := p.Check(context.Background(), req(-100, user)); err != nil {
			t.Fatal(err)
		}
	}
	if fa.calls.Load() != 0 || fb.calls.Load() != 4 {
		t.Fatalf("a=%d b=%d, want the less loaded b to take all 4", fa.calls.Load(), fb.calls.Load())
	}
}

func TestACallerOverItsQuotaIsRefusedNotRetriedOnAnotherBot(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	p, _ := newPool(a)
	p.Sink(a).OnMyChatMember(rights(-100, "administrator", true))
	if _, err := p.Check(context.Background(), memberv1.CheckRequest{ChatID: -100, TelegramID: 1}); err == nil {
		t.Fatal("a request without a caller must be refused")
	}
}

func TestSuggestionsAreOrderedByLoadAndSkipUnhealthyBots(t *testing.T) {
	a, _ := newBot("a_bot", 1) // one covered chat: score 10
	b, _ := newBot("b_bot", 2) // 30 checks: score 30
	c, _ := newBot("c_bot", 3) // idle: score 0
	d, _ := newBot("d_bot", 4) // would be best, but its token was refused
	d.Reject()
	p, _ := newPool(a, b, c, d)
	p.Sink(a).OnMyChatMember(rights(-100, "administrator", true))
	for range 30 {
		b.load.add(epoch)
	}

	reply, err := p.Suggest(memberv1.SuggestRequest{Caller: "ads", N: 5})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range reply.Bots {
		names = append(names, s.Username)
		if s.AddURL != memberv1.AddURL(s.Username) {
			t.Errorf("add url %q", s.AddURL)
		}
	}
	if want := []string{"c_bot", "a_bot", "b_bot"}; len(names) != 3 || names[0] != want[0] || names[1] != want[1] || names[2] != want[2] {
		t.Fatalf("order %v, want %v", names, want)
	}
	if reply.Bots[1].Chats != 1 || reply.Bots[2].ChecksPerHour != 30 {
		t.Fatalf("figures %+v", reply.Bots)
	}
	if two, _ := p.Suggest(memberv1.SuggestRequest{Caller: "ads", N: 2}); len(two.Bots) != 2 {
		t.Fatalf("N=2 gave %d bots", len(two.Bots))
	}
}

func TestACoveredChatEmitsEventsOnlyWhenCoverageFlips(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	b, _ := newBot("b_bot", 2)
	p, ev := newPool(a, b)
	chat := int64(-100)

	p.Sink(a).OnMyChatMember(rights(chat, "administrator", false)) // admin but cannot invite
	if len(ev.list()) != 0 {
		t.Fatalf("an admin without the invite right does not cover: %v", ev.list())
	}
	p.Sink(a).OnMyChatMember(rights(chat, "administrator", true)) // gains
	p.Sink(b).OnMyChatMember(rights(chat, "administrator", true)) // already covered
	p.Sink(a).OnMyChatMember(rights(chat, "left", false))         // b still covers
	p.Sink(b).OnMyChatMember(rights(chat, "kicked", false))       // loses
	got := ev.list()
	if len(got) != 2 || !got[0].Covered || got[1].Covered || got[0].ChatID != chat || got[1].At.IsZero() {
		t.Fatalf("events %+v, want gained then lost", got)
	}
	if err := got[0].Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestABotWhoseTokenWasRefusedNeverCountsAsCoverage(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	b, _ := newBot("b_bot", 2)
	p, ev := newPool(a, b)
	p.Sink(a).OnMyChatMember(rights(-100, "administrator", true))
	a.Reject()

	got, err := p.Standing(context.Background(), memberv1.StandingRequest{Caller: "ads", ChatID: -100})
	if err != nil || got.Covered {
		t.Fatalf("%+v %v", got, err)
	}
	// The other bot keeps working.
	p.Sink(b).OnMyChatMember(rights(-100, "administrator", true))
	got, _ = p.Standing(context.Background(), memberv1.StandingRequest{Caller: "ads", ChatID: -100})
	if !got.Covered || len(got.Bots) != 1 || got.Bots[0].Username != "b_bot" || !got.Bots[0].CanInvite {
		t.Fatalf("%+v", got)
	}
	view, _ := p.View(memberv1.PoolRequest{Caller: "panel"})
	if len(view.Bots) != 2 || view.Bots[0].Healthy || !view.Bots[1].Healthy {
		t.Fatalf("view %+v", view)
	}
	if len(ev.list()) == 0 {
		t.Fatal("expected the gain to be announced")
	}
}

func TestStandingRelearnsACoveredChatAfterARestartByAskingTelegramAboutItself(t *testing.T) {
	a, fa := newBot("a_bot", 1)
	fa.own = tg.ChatMember{Status: "administrator", CanInviteUsers: true}
	b, _ := newBot("b_bot", 2) // asked too, and is not in the chat
	p, ev := newPool(a, b)

	got, err := p.Standing(context.Background(), memberv1.StandingRequest{Caller: "ads", ChatID: -100})
	if err != nil || !got.Covered {
		t.Fatalf("%+v %v", got, err)
	}
	if evs := ev.list(); len(evs) != 1 || !evs[0].Covered {
		t.Fatalf("events %+v", evs)
	}
	before := fa.calls.Load()
	if _, _ = p.Standing(context.Background(), memberv1.StandingRequest{Caller: "ads", ChatID: -100}); fa.calls.Load() != before {
		t.Fatal("a known standing must not be asked again")
	}
}

func TestRequestsThatBreakTheirContractAreRefused(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	p, _ := newPool(a)
	if _, err := p.Standing(context.Background(), memberv1.StandingRequest{}); err == nil {
		t.Error("standing")
	}
	if _, err := p.Suggest(memberv1.SuggestRequest{Caller: "x", N: 9}); err == nil {
		t.Error("suggest")
	}
	if _, err := p.View(memberv1.PoolRequest{}); err == nil {
		t.Error("view")
	}
	if _, err := p.Check(context.Background(), memberv1.CheckRequest{}); err == nil {
		t.Error("check")
	}
}

func TestLoadForgetsChecksOlderThanAnHour(t *testing.T) {
	var l load
	l.add(epoch)
	l.add(epoch.Add(30 * time.Minute))
	if got := l.perHour(epoch.Add(30 * time.Minute)); got != 2 {
		t.Fatalf("got %d, want 2", got)
	}
	if got := l.perHour(epoch.Add(61 * time.Minute)); got != 1 {
		t.Fatalf("got %d, want 1: the first check is over an hour old", got)
	}
}

// A loss names who took the bot out, when Telegram says.
func TestALossNamesWhoRemovedTheBot(t *testing.T) {
	a, _ := newBot("a_bot", 1)
	p, ev := newPool(a)
	p.Sink(a).OnMyChatMember(rights(-100, "administrator", true))
	u := rights(-100, "kicked", false)
	u.From = tg.User{ID: 77, FirstName: "Sam", Username: "sam"}
	p.Sink(a).OnMyChatMember(u)
	got := ev.list()
	if len(got) != 2 || got[0].RemovedBy != 0 || got[1].RemovedBy != 77 || got[1].RemovedByName != "Sam @sam" {
		t.Fatalf("%+v", got)
	}
}
