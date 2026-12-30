package check_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/check"
	"github.com/mrjvadi/products/member/internal/store"
)

const chat = int64(-100)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// fakeTG is a fake Bot API: status per (chat,user), a count of calls, and an
// optional error.
type fakeTG struct {
	mu     sync.Mutex
	status map[[2]int64]tg.ChatMember
	calls  atomic.Int64
	err    error
	gate   chan struct{} // when set, getChatMember waits for it
}

func (f *fakeTG) GetChatMember(_ context.Context, c, u int64) (tg.ChatMember, error) {
	f.calls.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return tg.ChatMember{}, f.err
	}
	if m, ok := f.status[[2]int64{c, u}]; ok {
		return m, nil
	}
	return tg.ChatMember{Status: "left"}, nil
}

func (f *fakeTG) set(c, u int64, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status[[2]int64{c, u}] = tg.ChatMember{Status: status, User: tg.User{ID: u}}
}

type fakeChans struct{ m map[int64]store.Channel }

func (f fakeChans) Channel(_ context.Context, id int64) (store.Channel, error) {
	if c, ok := f.m[id]; ok {
		return c, nil
	}
	return store.Channel{}, store.ErrNotFound
}
func (f fakeChans) Channels(context.Context) ([]store.Channel, error) {
	var out []store.Channel
	for _, c := range f.m {
		out = append(out, c)
	}
	return out, nil
}

type fakeReqs struct {
	mu sync.Mutex
	at map[[2]int64]time.Time
}

func (f *fakeReqs) HasRequest(_ context.Context, c, u int64, since time.Time) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.at[[2]int64{c, u}]
	return ok && at.After(since), nil
}
func (f *fakeReqs) DropRequest(_ context.Context, c, u int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.at, [2]int64{c, u})
	return nil
}
func (f *fakeReqs) add(c, u int64, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at[[2]int64{c, u}] = at
}

type rig struct {
	svc   *check.Service
	tg    *fakeTG
	chans fakeChans
	reqs  *fakeReqs
	clk   *clock
}

func setup(t *testing.T) *rig {
	t.Helper()
	r := &rig{tg: &fakeTG{status: map[[2]int64]tg.ChatMember{}}, reqs: &fakeReqs{at: map[[2]int64]time.Time{}},
		clk:   &clock{t: time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)},
		chans: fakeChans{m: map[int64]store.Channel{chat: {ChatID: chat, State: store.StateOK, AcceptRequests: true}}}}
	r.svc = check.New(r.tg, r.chans, r.reqs, r.clk.now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return r
}

func (r *rig) check(t *testing.T, user int64) linkv1.CheckResult {
	t.Helper()
	res, err := r.svc.Check(context.Background(), "peer", chat, user)
	if err != nil {
		t.Fatal(err)
	}
	if err := res.Validate(); err != nil {
		t.Fatal("the answer contradicts itself:", err)
	}
	return res
}

// M1
func TestTheFourAnswers(t *testing.T) {
	r := setup(t)
	r.tg.set(chat, 1, "member")
	r.tg.set(chat, 4, "administrator")
	r.reqs.add(chat, 3, r.clk.now())
	cases := []struct {
		user  int64
		state linkv1.State
		pass  bool
	}{{1, linkv1.StateMember, true}, {4, linkv1.StateMember, true}, {2, linkv1.StateAbsent, false}, {3, linkv1.StateRequested, true}}
	for _, c := range cases {
		if got := r.check(t, c.user); got.State != c.state || got.Pass != c.pass {
			t.Errorf("user %d: %+v", c.user, got)
		}
	}
	r.tg.err = &tg.APIError{Code: 500, Description: "boom"}
	if got := r.check(t, 9); got.State != linkv1.StateUnknown || got.Pass {
		t.Fatalf("a Telegram failure must be unknown: %+v", got)
	}
}

// M1, M2
func TestARequestPassesOnlyWhenTheChannelAcceptsRequests(t *testing.T) {
	r := setup(t)
	r.reqs.add(chat, 3, r.clk.now())
	c := r.chans.m[chat]
	c.AcceptRequests = false
	r.chans.m[chat] = c
	if got := r.check(t, 3); got.State != linkv1.StateRequested || got.Pass {
		t.Fatalf("%+v", got)
	}
}

// M2
func TestAnOldRequestNoLongerCountsAndAKickedUserLosesIt(t *testing.T) {
	r := setup(t)
	r.reqs.add(chat, 3, r.clk.now())
	r.clk.add(31 * 24 * time.Hour)
	if got := r.check(t, 3); got.State != linkv1.StateAbsent {
		t.Fatalf("a request older than 30 days counted: %+v", got)
	}
	r.reqs.add(chat, 5, r.clk.now())
	r.tg.set(chat, 5, "kicked")
	if got := r.check(t, 5); got.State != linkv1.StateAbsent || got.Pass {
		t.Fatalf("%+v", got)
	}
	if ok, _ := r.reqs.HasRequest(context.Background(), chat, 5, time.Time{}); ok {
		t.Fatal("the kicked user's request was kept")
	}
}

// M5
func TestAChatThatIsNotOneOfOursIsUnknownWithoutAskingTelegram(t *testing.T) {
	r := setup(t)
	res, err := r.svc.Check(context.Background(), "peer", -555, 1)
	if err != nil || res.State != linkv1.StateUnknown || res.Pass {
		t.Fatal(res, err)
	}
	if r.tg.calls.Load() != 0 {
		t.Fatal("Telegram was asked about a chat that is not ours")
	}
}

// M4
func TestALostChannelAnswersUnknownWithoutAskingTelegram(t *testing.T) {
	r := setup(t)
	r.tg.set(chat, 1, "member")
	c := r.chans.m[chat]
	c.State = store.StateLost
	r.chans.m[chat] = c
	if got := r.check(t, 1); got.State != linkv1.StateUnknown || got.Pass {
		t.Fatalf("%+v", got)
	}
	if r.tg.calls.Load() != 0 {
		t.Fatal("asked Telegram about a lost channel")
	}
}

// M6
func TestMemberIsCachedTenMinutesAbsentThirtySecondsUnknownNever(t *testing.T) {
	r := setup(t)
	r.tg.set(chat, 1, "member")
	r.check(t, 1)
	r.check(t, 1)
	if r.tg.calls.Load() != 1 {
		t.Fatal("a member was not cached")
	}
	r.clk.add(9*time.Minute + 59*time.Second)
	r.check(t, 1)
	if r.tg.calls.Load() != 1 {
		t.Fatal("a member expired early")
	}
	r.clk.add(2 * time.Second)
	r.check(t, 1)
	if r.tg.calls.Load() != 2 {
		t.Fatal("a member never expired")
	}

	r.check(t, 2) // absent
	r.check(t, 2)
	calls := r.tg.calls.Load()
	r.clk.add(31 * time.Second)
	r.check(t, 2)
	if r.tg.calls.Load() != calls+1 {
		t.Fatal("absent was cached too long")
	}

	r.tg.err = &tg.APIError{Code: 500, Description: "boom"}
	before := r.tg.calls.Load()
	r.check(t, 7)
	r.check(t, 7)
	if r.tg.calls.Load() != before+2 {
		t.Fatal("an unknown answer was cached")
	}
}

// M6
func TestChatMemberAndJoinRequestEventsChangeTheAnswerAtOnce(t *testing.T) {
	r := setup(t)
	if got := r.check(t, 2); got.State != linkv1.StateAbsent {
		t.Fatal(got)
	}
	// a join request arrives: the cached "absent" must not hide it
	r.reqs.add(chat, 2, r.clk.now())
	if got := r.check(t, 2); got.State != linkv1.StateRequested {
		t.Fatalf("a request did not show at once: %+v", got)
	}
	calls := r.tg.calls.Load()
	// the request is approved: chat_member says member
	r.svc.OnChatMember(tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat}, Date: r.clk.now().Unix(),
		NewChatMember: tg.ChatMember{Status: "member", User: tg.User{ID: 2}}})
	if got := r.check(t, 2); got.State != linkv1.StateMember {
		t.Fatalf("an event did not reach the cache: %+v", got)
	}
	if r.tg.calls.Load() != calls {
		t.Fatal("the event should have made a new call unnecessary")
	}
	// and the user leaves (the events handler forgets the request, see package events)
	_ = r.reqs.DropRequest(context.Background(), chat, 2)
	r.svc.OnChatMember(tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat}, Date: r.clk.now().Unix() + 1,
		NewChatMember: tg.ChatMember{Status: "left", User: tg.User{ID: 2}}})
	if got := r.check(t, 2); got.State != linkv1.StateAbsent {
		t.Fatalf("%+v", got)
	}
}

// M6
func TestTheBotLosingAdminStopsTheAnswersAtOnce(t *testing.T) {
	r := setup(t)
	r.tg.set(chat, 1, "member")
	r.check(t, 1)
	r.svc.OnMyChatMember(tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat, Type: "channel"}, NewChatMember: tg.ChatMember{Status: "member"}})
	calls := r.tg.calls.Load()
	r.check(t, 9)
	if got := r.check(t, 9); got.State != linkv1.StateUnknown {
		t.Fatal(got)
	}
	if r.tg.calls.Load() != calls {
		t.Fatal("asked Telegram although the bot knows it is not an admin")
	}
}

// M6
func TestTheSameQuestionInFlightMakesOneTelegramCall(t *testing.T) {
	r := setup(t)
	r.tg.gate = make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = r.svc.Check(context.Background(), "peer", chat, 1)
		}()
	}
	for i := 0; i < 200 && r.tg.calls.Load() == 0; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond) // let the others join the flight
	close(r.tg.gate)
	wg.Wait()
	if n := r.tg.calls.Load(); n != 1 {
		t.Fatalf("%d calls for one question", n)
	}
}

// M6
func TestATooManyRequestsAnswerPausesTelegramCallsAndAnswersUnknown(t *testing.T) {
	r := setup(t)
	r.tg.err = &tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: 5 * time.Second}
	if got := r.check(t, 1); got.State != linkv1.StateUnknown {
		t.Fatal(got)
	}
	calls := r.tg.calls.Load()
	r.tg.err = nil
	r.tg.set(chat, 1, "member")
	if got := r.check(t, 1); got.State != linkv1.StateUnknown || r.tg.calls.Load() != calls {
		t.Fatal("asked Telegram during the pause", got)
	}
	r.clk.add(6 * time.Second)
	if got := r.check(t, 1); got.State != linkv1.StateMember {
		t.Fatal("did not resume after the pause", got)
	}
}

func TestChannelsAreListedWithTheirState(t *testing.T) {
	r := setup(t)
	r.chans.m[-200] = store.Channel{ChatID: -200, Title: "Lost", State: store.StateLost, Username: "lostone"}
	out, err := r.svc.Channels(context.Background())
	if err != nil || len(out.Channels) != 2 {
		t.Fatal(out, err)
	}
	for _, c := range out.Channels {
		if c.ChatID == -200 && (c.OK || c.URL != "https://t.me/lostone") {
			t.Fatal(c)
		}
		if c.ChatID == chat && (!c.OK || !c.AcceptsRequests) {
			t.Fatal(c)
		}
	}
}

func TestWithAcceptingOffAPendingRequestNeverPasses(t *testing.T) {
	r := setup(t)
	r.reqs.at[[2]int64{chat, 9}] = r.clk.now()
	if !r.check(t, 9).Pass {
		t.Fatal("a request passes while the channel accepts it")
	}
	r.svc.Accepting = func(context.Context) bool { return false }
	if r.check(t, 9).Pass {
		t.Fatal("a request passed with the feature off")
	}
}
