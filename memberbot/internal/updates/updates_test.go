package updates

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

func quiet() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

type call struct {
	offset  int64
	allowed []string
}

// script plays back one response per poll, then blocks until ctx ends.
type script struct {
	mu    sync.Mutex
	steps []step
	calls []call
}
type step struct {
	ups []tg.Update
	err error
}

func (s *script) GetUpdatesFor(ctx context.Context, offset int64, _ time.Duration, allowed []string) ([]tg.Update, error) {
	s.mu.Lock()
	s.calls = append(s.calls, call{offset, allowed})
	if len(s.steps) == 0 {
		s.mu.Unlock()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	st := s.steps[0]
	s.steps = s.steps[1:]
	s.mu.Unlock()
	return st.ups, st.err
}

func (s *script) snapshot() []call {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]call(nil), s.calls...)
}

type sink struct {
	mu   sync.Mutex
	mine []tg.ChatMemberUpdated
	them []tg.ChatMemberUpdated
}

func (k *sink) OnMyChatMember(u tg.ChatMemberUpdated) {
	k.mu.Lock()
	k.mine = append(k.mine, u)
	k.mu.Unlock()
}
func (k *sink) OnChatMember(u tg.ChatMemberUpdated) {
	k.mu.Lock()
	k.them = append(k.them, u)
	k.mu.Unlock()
}

func run(t *testing.T, src *script, snk Sink, waits *[]time.Duration, until func() bool) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var wmu sync.Mutex
	p := &Poller{Source: src, Sink: snk, Log: quiet(), Wait: func(ctx context.Context, d time.Duration) bool {
		wmu.Lock()
		*waits = append(*waits, d)
		wmu.Unlock()
		return ctx.Err() == nil
	}}
	done := make(chan struct{})
	go func() { p.Run(ctx); close(done) }()
	for dl := time.Now().Add(2 * time.Second); !until() && time.Now().Before(dl); {
		time.Sleep(time.Millisecond)
	}
	cancel()
	<-done
}

func TestThePollerAsksForTheTwoChatMemberKindsAndAcknowledgesWithTheOffset(t *testing.T) {
	src := &script{steps: []step{
		{ups: []tg.Update{{UpdateID: 10, MyChatMember: &tg.ChatMemberUpdated{}}, {UpdateID: 11, ChatMember: &tg.ChatMemberUpdated{}}}},
		{ups: nil},
	}}
	snk := &sink{}
	var waits []time.Duration
	run(t, src, snk, &waits, func() bool { return len(src.snapshot()) >= 3 })

	calls := src.snapshot()
	if calls[0].offset != 0 || calls[1].offset != 12 || calls[2].offset != 12 {
		t.Fatalf("offsets %+v: the next offset is the last id seen plus one", calls)
	}
	if len(calls[0].allowed) != 5 || calls[0].allowed[0] != "my_chat_member" || calls[0].allowed[1] != "chat_member" ||
		calls[0].allowed[2] != "message" || calls[0].allowed[3] != "callback_query" || calls[0].allowed[4] != "chat_join_request" {
		t.Fatalf("allowed = %v", calls[0].allowed)
	}
	if len(snk.mine) != 1 || len(snk.them) != 1 {
		t.Fatalf("each update goes to its handler: %d %d", len(snk.mine), len(snk.them))
	}
}

func TestErrorsBackOffExponentiallyAndASuccessResetsIt(t *testing.T) {
	boom := errors.New("tg: getUpdates: network error")
	src := &script{steps: []step{{err: boom}, {err: boom}, {err: boom}, {}, {err: boom}}}
	var waits []time.Duration
	run(t, src, &sink{}, &waits, func() bool { return len(src.snapshot()) >= 6 })
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, time.Second}
	if len(waits) < len(want) {
		t.Fatalf("waits = %v", waits)
	}
	for i, w := range want {
		if waits[i] != w {
			t.Fatalf("waits = %v, want prefix %v", waits, want)
		}
	}
}

func TestBackoffIsCapped(t *testing.T) {
	boom := errors.New("x")
	steps := make([]step, 12)
	for i := range steps {
		steps[i] = step{err: boom}
	}
	src := &script{steps: steps}
	var waits []time.Duration
	run(t, src, &sink{}, &waits, func() bool { return len(src.snapshot()) >= 12 })
	for _, w := range waits {
		if w > 30*time.Second {
			t.Fatalf("waits = %v", waits)
		}
	}
}

func TestA429IsWaitedOutForRetryAfter(t *testing.T) {
	src := &script{steps: []step{{err: &tg.APIError{Method: "getUpdates", Code: 429, RetryAfter: 17 * time.Second}}}}
	var waits []time.Duration
	run(t, src, &sink{}, &waits, func() bool { return len(src.snapshot()) >= 2 })
	if len(waits) == 0 || waits[0] != 17*time.Second {
		t.Fatalf("waits = %v", waits)
	}
}

func TestAConflictWithAnotherPollerKeepsRetryingSlowly(t *testing.T) {
	src := &script{steps: []step{{err: &tg.APIError{Code: 409, Description: "Conflict: terminated by other getUpdates request"}}}}
	var waits []time.Duration
	run(t, src, &sink{}, &waits, func() bool { return len(src.snapshot()) >= 2 })
	if len(waits) == 0 || waits[0] != time.Second {
		t.Fatalf("waits = %v", waits)
	}
}

func TestCancellingTheContextStopsTheLoop(t *testing.T) {
	src := &script{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { (&Poller{Source: src, Sink: &sink{}, Log: quiet()}).Run(ctx); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the loop did not stop")
	}
}

type extraSink struct {
	sink
	msgs, cbs, joins int
}

func (e *extraSink) OnMessage(tg.Message)                 { e.msgs++ }
func (e *extraSink) OnCallback(tg.CallbackQuery)          { e.cbs++ }
func (e *extraSink) OnChatJoinRequest(tg.ChatJoinRequest) { e.joins++ }

func TestMessagesAndButtonPressesReachASinkThatTakesThemAndNoOtherSink(t *testing.T) {
	ups := []tg.Update{{UpdateID: 1, Message: &tg.Message{}}, {UpdateID: 2, CallbackQuery: &tg.CallbackQuery{}}, {UpdateID: 3, ChatJoinRequest: &tg.ChatJoinRequest{}}}
	src := &script{steps: []step{{ups: ups}, {ups: nil}}}
	ex := &extraSink{}
	var waits []time.Duration
	run(t, src, ex, &waits, func() bool { return len(src.snapshot()) >= 3 })
	if ex.msgs != 1 || ex.cbs != 1 || ex.joins != 1 {
		t.Fatalf("extras %d %d %d", ex.msgs, ex.cbs, ex.joins)
	}
	src2 := &script{steps: []step{{ups: ups}, {ups: nil}}}
	plain := &sink{}
	run(t, src2, plain, &waits, func() bool { return len(src2.snapshot()) >= 3 })
}
