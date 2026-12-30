package checker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// clock is a time the test moves by hand.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)} }
func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// fakeTG answers getChatMember from a function and counts the calls.
type fakeTG struct {
	calls atomic.Int64
	fn    func(ctx context.Context, chat, user int64) (tg.ChatMember, error)
}

func (f *fakeTG) GetChatMember(ctx context.Context, chat, user int64) (tg.ChatMember, error) {
	f.calls.Add(1)
	return f.fn(ctx, chat, user)
}

func always(status string) *fakeTG {
	return &fakeTG{fn: func(_ context.Context, _, user int64) (tg.ChatMember, error) {
		return tg.ChatMember{Status: status, User: tg.User{ID: user}}, nil
	}}
}

func failing(err error) *fakeTG {
	return &fakeTG{fn: func(context.Context, int64, int64) (tg.ChatMember, error) { return tg.ChatMember{}, err }}
}

func apiErr(code int, desc string) error {
	return &tg.APIError{Method: "getChatMember", Code: code, Description: desc}
}

func setup(t *testing.T, f Telegram, cfg Config) (*Checker, *clock) {
	t.Helper()
	clk := newClock()
	var iface Telegram = f
	return New(iface, cfg, clk.now, quiet()), clk
}

func req(chat, user int64) memberv1.CheckRequest {
	return memberv1.CheckRequest{Caller: "ads", ChatID: chat, TelegramID: user}
}

func mustCheck(t *testing.T, c *Checker, r memberv1.CheckRequest) Result {
	t.Helper()
	res, err := c.Check(context.Background(), r)
	if err != nil {
		t.Fatalf("check: %v", err)
	}
	return res
}

func TestTelegramStatusesMapToTheContractsVerdict(t *testing.T) {
	no, yes := false, true
	for _, tc := range []struct {
		name   string
		cm     tg.ChatMember
		status memberv1.Status
		member bool
	}{
		{"creator", tg.ChatMember{Status: "creator"}, memberv1.StatusCreator, true},
		{"administrator", tg.ChatMember{Status: "administrator"}, memberv1.StatusAdministrator, true},
		{"member", tg.ChatMember{Status: "member"}, memberv1.StatusMember, true},
		{"left", tg.ChatMember{Status: "left"}, memberv1.StatusLeft, false},
		{"kicked", tg.ChatMember{Status: "kicked"}, memberv1.StatusKicked, false},
		{"a restricted user who is still in the chat stays restricted and counts", tg.ChatMember{Status: "restricted", IsMember: &yes}, memberv1.StatusRestricted, true},
		{"a restricted user who has left is reported as left, so the contract does not count them", tg.ChatMember{Status: "restricted", IsMember: &no}, memberv1.StatusLeft, false},
		{"restricted with no is_member field is taken as in the chat", tg.ChatMember{Status: "restricted"}, memberv1.StatusRestricted, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTG{fn: func(context.Context, int64, int64) (tg.ChatMember, error) { return tc.cm, nil }}
			c, _ := setup(t, f, Config{})
			got := mustCheck(t, c, req(-100, 5)).Reply
			if got.Status != tc.status || got.Member != tc.member || got.Unverifiable {
				t.Fatalf("got %+v, want status=%s member=%v", got, tc.status, tc.member)
			}
			if got.Member != got.Status.InChat() {
				t.Fatal("the verdict must agree with the contract's InChat for the status we report")
			}
		})
	}
}

func TestAStatusWeDoNotKnowIsUnverifiableNotAGuess(t *testing.T) {
	c, _ := setup(t, always("something_new"), Config{})
	got := mustCheck(t, c, req(-100, 5)).Reply
	if !got.Unverifiable || got.Member {
		t.Fatalf("got %+v", got)
	}
	if c.CacheLen() != 0 {
		t.Fatal("an unverifiable answer must never be cached")
	}
}

func TestTheTelegramErrorTable(t *testing.T) {
	for _, tc := range []struct {
		name         string
		err          error
		unverifiable bool
		status       memberv1.Status
		lost         bool // chat is marked as one the bot cannot see
	}{
		{"user not found means not in the chat", apiErr(400, "Bad Request: user not found"), false, memberv1.StatusLeft, false},
		{"PARTICIPANT_ID_INVALID means not in the chat", apiErr(400, "Bad Request: PARTICIPANT_ID_INVALID"), false, memberv1.StatusLeft, false},
		{"matching ignores case", apiErr(400, "bad request: USER NOT FOUND"), false, memberv1.StatusLeft, false},
		{"bot is not a member of the chat", apiErr(403, "Forbidden: bot is not a member of the channel chat"), true, memberv1.StatusUnknown, true},
		{"bot was kicked", apiErr(403, "Forbidden: bot was kicked from the supergroup chat"), true, memberv1.StatusUnknown, true},
		{"chat not found", apiErr(400, "Bad Request: chat not found"), true, memberv1.StatusUnknown, true},
		{"member list is inaccessible", apiErr(400, "Bad Request: member list is inaccessible"), true, memberv1.StatusUnknown, true},
		{"CHAT_ADMIN_REQUIRED", apiErr(400, "Bad Request: CHAT_ADMIN_REQUIRED"), true, memberv1.StatusUnknown, true},
		{"a 5xx is unverifiable and says nothing about the chat", apiErr(502, "Bad Gateway"), true, memberv1.StatusUnknown, false},
		{"an unrecognised 400 is unverifiable and says nothing about the chat", apiErr(400, "Bad Request: something new"), true, memberv1.StatusUnknown, false},
		{"a network error is unverifiable", fmt.Errorf("tg: getChatMember: %w", tg.ErrNetwork), true, memberv1.StatusUnknown, false},
		{"a timeout is unverifiable", fmt.Errorf("tg: getChatMember: %w", tg.ErrTimeout), true, memberv1.StatusUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := failing(tc.err)
			c, _ := setup(t, f, Config{})
			got := mustCheck(t, c, req(-100, 5)).Reply
			if got.Unverifiable != tc.unverifiable || got.Status != tc.status || got.Member {
				t.Fatalf("got %+v", got)
			}
			if got.CheckedAt.IsZero() {
				t.Fatal("CheckedAt must be set even on an unverifiable answer")
			}
			again := mustCheck(t, c, req(-100, 6)).Reply // another user, same chat
			wantCalls := int64(2)
			if tc.lost {
				wantCalls = 1 // the second question never reaches Telegram
			}
			if f.calls.Load() != wantCalls || !again.Unverifiable && tc.unverifiable {
				t.Fatalf("calls=%d (want %d), again=%+v", f.calls.Load(), wantCalls, again)
			}
			if c.IsKnownNotAdmin(-100) != tc.lost {
				t.Fatalf("lost mark = %v, want %v", !tc.lost, tc.lost)
			}
		})
	}
}

func TestAUserTelegramDoesNotKnowIsCachedAsANonMember(t *testing.T) {
	f := failing(apiErr(400, "Bad Request: user not found"))
	c, _ := setup(t, f, Config{})
	mustCheck(t, c, req(-100, 5))
	res := mustCheck(t, c, req(-100, 5))
	if !res.Cached || f.calls.Load() != 1 {
		t.Fatalf("a real 'not in the chat' is an answer like any other: cached=%v calls=%d", res.Cached, f.calls.Load())
	}
}

func TestACachedAnswerIsServedUntilItsTTLThenAskedAgainAndNonMembersAreBelievedForLess(t *testing.T) {
	var status atomic.Value
	status.Store("member")
	f := &fakeTG{fn: func(_ context.Context, _, user int64) (tg.ChatMember, error) {
		return tg.ChatMember{Status: status.Load().(string)}, nil
	}}
	c, clk := setup(t, f, Config{MemberTTL: 10 * time.Minute, NonMemberTTL: time.Minute})

	mustCheck(t, c, req(-100, 1))
	clk.advance(9 * time.Minute)
	if res := mustCheck(t, c, req(-100, 1)); !res.Cached || f.calls.Load() != 1 {
		t.Fatalf("a member is believed for 10 minutes: %+v calls=%d", res, f.calls.Load())
	}
	clk.advance(2 * time.Minute) // 11 minutes in
	if res := mustCheck(t, c, req(-100, 1)); res.Cached || f.calls.Load() != 2 {
		t.Fatalf("after the TTL Telegram is asked again: %+v calls=%d", res, f.calls.Load())
	}

	status.Store("left")
	mustCheck(t, c, req(-100, 2))
	clk.advance(59 * time.Second)
	if res := mustCheck(t, c, req(-100, 2)); !res.Cached {
		t.Fatal("a non-member is believed for a minute")
	}
	clk.advance(2 * time.Second) // 61s
	status.Store("member")       // they joined meanwhile
	res := mustCheck(t, c, req(-100, 2))
	if res.Cached || !res.Reply.Member {
		t.Fatalf("someone who just joined must not wait out a long TTL: %+v", res)
	}
}

func TestCheckedAtIsWhenTelegramWasAskedNotWhenTheCacheAnswered(t *testing.T) {
	c, clk := setup(t, always("member"), Config{})
	first := mustCheck(t, c, req(-100, 1)).Reply
	clk.advance(5 * time.Minute)
	second := mustCheck(t, c, req(-100, 1))
	if !second.Cached || !second.Reply.CheckedAt.Equal(first.CheckedAt) {
		t.Fatalf("a caller measures an answer's age by CheckedAt: first=%v second=%v", first.CheckedAt, second.Reply.CheckedAt)
	}
	if !first.CheckedAt.Equal(clk.now().Add(-5 * time.Minute)) {
		t.Fatal("CheckedAt of a fresh answer is the time of the Telegram call")
	}
}

func TestConcurrentIdenticalChecksMakeOneTelegramCall(t *testing.T) {
	release := make(chan struct{})
	f := &fakeTG{fn: func(context.Context, int64, int64) (tg.ChatMember, error) {
		<-release
		return tg.ChatMember{Status: "member"}, nil
	}}
	c, _ := setup(t, f, Config{CallerRate: 1000, CallerBurst: 1000})

	const n = 50
	var wg sync.WaitGroup
	replies := make([]memberv1.CheckReply, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := c.Check(context.Background(), req(-100, 7))
			if err != nil {
				t.Error(err)
			}
			replies[i] = res.Reply
		}()
	}
	// Let them pile up behind the one call before it is allowed to finish.
	deadline := time.Now().Add(2 * time.Second)
	for f.calls.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	if got := f.calls.Load(); got != 1 {
		t.Fatalf("telegram calls = %d, want 1", got)
	}
	for i, r := range replies {
		if !r.Member || r.Status != memberv1.StatusMember {
			t.Fatalf("reply %d: %+v", i, r)
		}
	}
}

func TestADifferentUserIsNotFoldedIntoSomeoneElsesCall(t *testing.T) {
	f := always("member")
	c, _ := setup(t, f, Config{})
	mustCheck(t, c, req(-100, 1))
	mustCheck(t, c, req(-100, 2))
	mustCheck(t, c, req(-200, 1))
	if f.calls.Load() != 3 {
		t.Fatalf("calls = %d, want one per (chat, user)", f.calls.Load())
	}
}

func TestACallerWhoGivesUpDoesNotCancelTheCallOthersWaitOn(t *testing.T) {
	release := make(chan struct{})
	f := &fakeTG{fn: func(context.Context, int64, int64) (tg.ChatMember, error) {
		<-release
		return tg.ChatMember{Status: "member"}, nil
	}}
	c, _ := setup(t, f, Config{})

	impatient, cancel := context.WithCancel(context.Background())
	got := make(chan memberv1.CheckReply, 1)
	go func() { res, _ := c.Check(impatient, req(-100, 1)); got <- res.Reply }()
	for f.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	patient := make(chan memberv1.CheckReply, 1)
	go func() { res, _ := c.Check(context.Background(), req(-100, 1)); patient <- res.Reply }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if r := <-got; !r.Unverifiable {
		t.Fatalf("a caller whose context ended gets an honest 'later': %+v", r)
	}
	close(release)
	if r := <-patient; !r.Member {
		t.Fatalf("the other caller still gets the real answer: %+v", r)
	}
}

func TestATelegram429PausesEveryCallForRetryAfter(t *testing.T) {
	var limited atomic.Bool
	limited.Store(true)
	f := &fakeTG{fn: func(context.Context, int64, int64) (tg.ChatMember, error) {
		if limited.Load() {
			return tg.ChatMember{}, &tg.APIError{Code: 429, Description: "Too Many Requests: retry after 30", RetryAfter: 30 * time.Second}
		}
		return tg.ChatMember{Status: "member"}, nil
	}}
	c, clk := setup(t, f, Config{})

	if got := mustCheck(t, c, req(-100, 1)).Reply; !got.Unverifiable {
		t.Fatalf("a 429 is unverifiable: %+v", got)
	}
	limited.Store(false)
	clk.advance(29 * time.Second)
	if got := mustCheck(t, c, req(-300, 9)).Reply; !got.Unverifiable || f.calls.Load() != 1 {
		t.Fatalf("a different chat must also wait out the pause without a call: %+v calls=%d", got, f.calls.Load())
	}
	clk.advance(2 * time.Second)
	if got := mustCheck(t, c, req(-300, 9)).Reply; !got.Member || f.calls.Load() != 2 {
		t.Fatalf("after retry_after the calls resume: %+v calls=%d", got, f.calls.Load())
	}
}

func TestA429WithoutRetryAfterStillPauses(t *testing.T) {
	f := failing(&tg.APIError{Code: 429, Description: "Too Many Requests"})
	c, _ := setup(t, f, Config{})
	mustCheck(t, c, req(-100, 1))
	mustCheck(t, c, req(-100, 2))
	if f.calls.Load() != 1 {
		t.Fatalf("calls = %d", f.calls.Load())
	}
}

func TestTheGlobalTelegramBudgetIsUnverifiableNotQueued(t *testing.T) {
	f := always("member")
	c, clk := setup(t, f, Config{TGRate: 1, TGBurst: 2, CallerRate: 1000, CallerBurst: 1000})
	var unver int
	for u := int64(1); u <= 5; u++ {
		if mustCheck(t, c, req(-100, u)).Reply.Unverifiable {
			unver++
		}
	}
	if f.calls.Load() != 2 || unver != 3 {
		t.Fatalf("calls=%d unverifiable=%d, want the burst of 2 and the rest refused", f.calls.Load(), unver)
	}
	clk.advance(time.Second)
	if mustCheck(t, c, req(-100, 6)).Reply.Unverifiable {
		t.Fatal("the budget refills")
	}
}

func TestOneCallerCannotUseUpAnothersQuota(t *testing.T) {
	c, _ := setup(t, always("member"), Config{CallerRate: 1, CallerBurst: 3})
	noisy := memberv1.CheckRequest{Caller: "inst_bad", ChatID: -100, TelegramID: 1}
	for i := 0; i < 3; i++ {
		if _, err := c.Check(context.Background(), noisy); err != nil {
			t.Fatal(err)
		}
	}
	_, err := c.Check(context.Background(), noisy)
	if errorsv1.CodeOf(err) != errorsv1.CodeResourceExhausted || !errorsv1.IsRetryable(err) {
		t.Fatalf("got %v", err)
	}
	if _, err := c.Check(context.Background(), memberv1.CheckRequest{Caller: "inst_good", ChatID: -100, TelegramID: 1}); err != nil {
		t.Fatalf("another caller is unaffected: %v", err)
	}
}

func TestCallerRatesOverrideTheDefaultForOneCaller(t *testing.T) {
	c, clk := setup(t, always("member"), Config{
		CallerRate: 1, CallerBurst: 2, CallerRates: map[string]float64{"ads": 10},
		TGRate: 1000, TGBurst: 1000,
	})
	n := func(caller string) int {
		ok := 0
		for i := 0; i < 100; i++ {
			if _, err := c.Check(context.Background(), memberv1.CheckRequest{Caller: caller, ChatID: -100, TelegramID: 1}); err == nil {
				ok++
			}
		}
		return ok
	}
	if got := n("ads"); got != 20 {
		t.Fatalf("ads burst = %d, want 20 (default burst scaled by 10x)", got)
	}
	if got := n("inst_1"); got != 2 {
		t.Fatalf("other callers keep the default: %d", got)
	}
	clk.advance(time.Second)
	if got := n("ads"); got != 10 {
		t.Fatalf("ads refills at 10/s: %d", got)
	}
}

func TestAnInvalidRequestIsRefusedBeforeAnythingElse(t *testing.T) {
	f := always("member")
	c, _ := setup(t, f, Config{})
	for _, r := range []memberv1.CheckRequest{
		{Caller: "", ChatID: -1, TelegramID: 1},
		{Caller: "ads", ChatID: 0, TelegramID: 1},
		{Caller: "ads", ChatID: -1, TelegramID: 0},
	} {
		_, err := c.Check(context.Background(), r)
		if errorsv1.CodeOf(err) != errorsv1.CodeInvalidArgument {
			t.Errorf("%+v: got %v", r, err)
		}
	}
	if f.calls.Load() != 0 {
		t.Fatal("an invalid request must not reach Telegram")
	}
}

func TestAChatTheBotIsKnownNotToAdministerIsAnsweredWithoutAskingTelegram(t *testing.T) {
	f := always("member")
	c, _ := setup(t, f, Config{})
	c.OnMyChatMember(tg.ChatMemberUpdated{Chat: tg.Chat{ID: -100, Type: "channel"}, NewChatMember: tg.ChatMember{Status: "left"}})
	got := mustCheck(t, c, req(-100, 1)).Reply
	if !got.Unverifiable || f.calls.Load() != 0 {
		t.Fatalf("got %+v calls=%d", got, f.calls.Load())
	}
	// A chat nothing is known about is asked: after a restart the map is empty.
	if got := mustCheck(t, c, req(-200, 1)).Reply; !got.Member || f.calls.Load() != 1 {
		t.Fatalf("an unknown chat is asked about: %+v", got)
	}
}

func TestMyChatMemberAddedAsAdminAndRemoved(t *testing.T) {
	f := always("member")
	c, _ := setup(t, f, Config{})
	chat := tg.Chat{ID: -100, Type: "channel"}
	upd := func(status string) {
		c.OnMyChatMember(tg.ChatMemberUpdated{Chat: chat, NewChatMember: tg.ChatMember{Status: status}})
	}

	upd("member") // present but not an admin: cannot see a channel's members
	if !mustCheck(t, c, req(-100, 1)).Reply.Unverifiable {
		t.Fatal("a plain member bot is not enough")
	}
	upd("administrator")
	if got := mustCheck(t, c, req(-100, 1)).Reply; !got.Member {
		t.Fatalf("promoted: %+v", got)
	}
	upd("kicked")
	if !mustCheck(t, c, req(-100, 2)).Reply.Unverifiable {
		t.Fatal("removed")
	}
	upd("creator")
	if mustCheck(t, c, req(-100, 3)).Reply.Unverifiable {
		t.Fatal("a creator is an admin")
	}
}

func TestAPrivateChatUpdateIsNotAChannel(t *testing.T) {
	c, _ := setup(t, always("member"), Config{})
	c.OnMyChatMember(tg.ChatMemberUpdated{Chat: tg.Chat{ID: 55, Type: "private"}, NewChatMember: tg.ChatMember{Status: "kicked"}})
	if c.IsKnownNotAdmin(55) {
		t.Fatal("a user blocking the bot must not enter the chat map")
	}
}

func TestALostMarkFromAnErrorLapsesSoAReAddedBotIsNoticedWithoutUpdates(t *testing.T) {
	var gone atomic.Bool
	gone.Store(true)
	f := &fakeTG{fn: func(context.Context, int64, int64) (tg.ChatMember, error) {
		if gone.Load() {
			return tg.ChatMember{}, apiErr(403, "Forbidden: bot was kicked from the channel chat")
		}
		return tg.ChatMember{Status: "member"}, nil
	}}
	c, clk := setup(t, f, Config{LostTTL: time.Minute})
	mustCheck(t, c, req(-100, 1))
	gone.Store(false)
	if !mustCheck(t, c, req(-100, 2)).Reply.Unverifiable {
		t.Fatal("still believed lost")
	}
	clk.advance(61 * time.Second)
	if !mustCheck(t, c, req(-100, 2)).Reply.Member {
		t.Fatal("after LostTTL Telegram is asked again")
	}
}

func TestAChatMemberUpdateReplacesTheCachedAnswer(t *testing.T) {
	f := always("member")
	c, clk := setup(t, f, Config{})
	mustCheck(t, c, req(-100, 42)) // cached as member

	left := clk.now().Add(time.Minute).Unix()
	clk.advance(time.Minute)
	c.OnChatMember(tg.ChatMemberUpdated{
		Chat: tg.Chat{ID: -100, Type: "channel"}, Date: left,
		OldChatMember: tg.ChatMember{Status: "member"},
		NewChatMember: tg.ChatMember{Status: "left", User: tg.User{ID: 42}},
	})
	res := mustCheck(t, c, req(-100, 42))
	if !res.Cached || res.Reply.Member || res.Reply.Status != memberv1.StatusLeft || f.calls.Load() != 1 {
		t.Fatalf("Telegram's own news beats the cache, with no new call: %+v calls=%d", res, f.calls.Load())
	}
	if res.Reply.CheckedAt.Unix() != left {
		t.Fatalf("CheckedAt is the update's date: %v", res.Reply.CheckedAt)
	}
}

func TestAChatMemberUpdateFillsAnEmptyCacheAndRestrictedLeaversAreLeft(t *testing.T) {
	f := always("member")
	c, clk := setup(t, f, Config{})
	no := false
	c.OnChatMember(tg.ChatMemberUpdated{
		Chat: tg.Chat{ID: -100}, Date: clk.now().Unix(),
		NewChatMember: tg.ChatMember{Status: "restricted", IsMember: &no, User: tg.User{ID: 9}},
	})
	res := mustCheck(t, c, req(-100, 9))
	if res.Reply.Member || res.Reply.Status != memberv1.StatusLeft || f.calls.Load() != 0 {
		t.Fatalf("%+v calls=%d", res, f.calls.Load())
	}
}

func TestALateChatMemberUpdateDoesNotOverwriteANewerAnswer(t *testing.T) {
	c, clk := setup(t, always("member"), Config{})
	stale := clk.now().Add(-time.Hour).Unix()
	mustCheck(t, c, req(-100, 42))
	c.OnChatMember(tg.ChatMemberUpdated{
		Chat: tg.Chat{ID: -100}, Date: stale,
		NewChatMember: tg.ChatMember{Status: "left", User: tg.User{ID: 42}},
	})
	if got := mustCheck(t, c, req(-100, 42)).Reply; !got.Member {
		t.Fatalf("an update older than the cached answer is history: %+v", got)
	}
}

func TestACacheOverTheLimitDropsTheOldestAnswers(t *testing.T) {
	c, _ := setup(t, always("member"), Config{CacheMax: 3, CallerRate: 1000, CallerBurst: 1000})
	for u := int64(1); u <= 5; u++ {
		mustCheck(t, c, req(-100, u))
	}
	if c.CacheLen() != 3 {
		t.Fatalf("cache holds %d", c.CacheLen())
	}
	if res := mustCheck(t, c, req(-100, 5)); !res.Cached {
		t.Fatal("the newest is kept")
	}
	if res := mustCheck(t, c, req(-100, 1)); res.Cached {
		t.Fatal("the oldest is gone")
	}
}

func TestWithoutATokenEveryCheckIsUnverifiable(t *testing.T) {
	c := New(nil, Config{}, nil, quiet())
	got, err := c.Check(context.Background(), req(-100, 1))
	if err != nil || !got.Reply.Unverifiable || got.Reply.Member {
		t.Fatalf("got %+v %v", got, err)
	}
	// Validation still applies: a malformed request is the caller's bug.
	if _, err := c.Check(context.Background(), memberv1.CheckRequest{}); errorsv1.CodeOf(err) != errorsv1.CodeInvalidArgument {
		t.Fatalf("got %v", err)
	}
}

func TestTheTelegramCallIsBoundedByItsOwnDeadline(t *testing.T) {
	f := &fakeTG{fn: func(ctx context.Context, _, _ int64) (tg.ChatMember, error) {
		<-ctx.Done()
		return tg.ChatMember{}, fmt.Errorf("tg: getChatMember: %w", tg.ErrTimeout)
	}}
	c, _ := setup(t, f, Config{TelegramTimeout: 30 * time.Millisecond})
	start := time.Now()
	got := mustCheck(t, c, req(-100, 1)).Reply
	if !got.Unverifiable || time.Since(start) > time.Second {
		t.Fatalf("got %+v after %v", got, time.Since(start))
	}
}

func TestAnErrorFromAnyOtherKindIsNotMistakenForANotFound(t *testing.T) {
	c, _ := setup(t, failing(errors.New("boom user not found")), Config{})
	if got := mustCheck(t, c, req(-100, 1)).Reply; !got.Unverifiable {
		t.Fatalf("only Telegram's own refusal may say 'not a member': %+v", got)
	}
}
