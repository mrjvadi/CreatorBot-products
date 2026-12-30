package pipeline_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/fakeagent"
	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

func oneFile(e *env) {
	e.ag.On("read_messages", readsFrom("@src", []map[string]any{fileMsg(10, "Heat.1995.1080p.mkv", 100, "")}))
}

func TestAProtectedSourceIsNotForwardedAgainOrWorkedAround(t *testing.T) {
	e := newEnv(t)
	oneFile(e)
	e.ag.On("forward_messages", func(fakeagent.Args) (any, error) {
		return nil, &tg.Error{Code: tg.CodeTelegram, Message: "Telegram rejected the request: CHAT_FORWARDS_RESTRICTED"}
	})
	e.steps(10)
	it := e.item(10, 0)
	if it.State != store.StateProtected || it.Reason != "protected_content" || it.FlightStep != "" {
		t.Fatalf("%+v", it)
	}
	if e.ag.Count("forward_messages") != 1 || e.ag.Count("send_file") != 0 || e.ag.Count("download_media") != 0 {
		t.Fatal("it tried to get around the protection")
	}
}

func TestAFloodWaitIsObeyedThenWorkResumes(t *testing.T) {
	e := newEnv(t)
	oneFile(e)
	flooded := true
	e.ag.On("forward_messages", func(fakeagent.Args) (any, error) {
		if flooded {
			return nil, &tg.Error{Code: tg.CodeFloodWait, Message: "slow down", RetryAfter: 300 * time.Second}
		}
		return map[string]any{"ok": true, "new_message_ids": []int{9}}, nil
	})
	ctx := context.Background()
	for i := 0; i < 3; i++ { // ingest, metadata, then the forward that floods
		e.w.Step(ctx, e.src.ID)
		e.clk.Advance(2 * time.Second)
	}
	if e.ag.Count("forward_messages") != 1 {
		t.Fatalf("forwards %d", e.ag.Count("forward_messages"))
	}
	src, _ := e.st.Source(ctx, e.src.ID)
	if src.PauseUntil == nil || src.Failures != 0 || src.State != "running" {
		t.Fatalf("source %+v", src)
	}
	// Still inside the flood wait: nothing is called.
	e.clk.Advance(100 * time.Second)
	before := len(e.ag.Calls())
	if d := e.w.Step(ctx, e.src.ID); d <= 0 || len(e.ag.Calls()) != before {
		t.Fatalf("worked during a flood wait (wait %v)", d)
	}
	flooded = false
	e.clk.Advance(400 * time.Second)
	e.steps(4)
	if it := e.item(10, 0); it.State != store.StatePublished {
		t.Fatalf("%+v", it)
	}
}

func TestATimeoutAfterAForwardIsNeverRepeatedAndIsParkedAsUncertain(t *testing.T) {
	e := newEnv(t)
	oneFile(e)
	e.ag.On("forward_messages", func(fakeagent.Args) (any, error) {
		return nil, &tg.Error{Code: tg.CodeTimeout, Message: "no reply"}
	})
	e.steps(12)
	it := e.item(10, 0)
	if it.State != store.StateUncertain || it.Reason != "write_uncertain:forward" {
		t.Fatalf("%+v", it)
	}
	if e.ag.Count("forward_messages") != 1 {
		t.Fatalf("forwarded %d times", e.ag.Count("forward_messages"))
	}
	src, _ := e.st.Source(context.Background(), e.src.ID)
	if src.LastError == "" || !src.ErrorNotified {
		t.Fatalf("operator not told: %+v", src)
	}
	if again, _ := e.st.NoteOnce(context.Background(), e.src.ID, "again"); again {
		t.Fatal("the operator would be told twice")
	}
}

func TestACrashBetweenTheMarkAndTheOutcomeNeverRepeatsTheWrite(t *testing.T) {
	e := newEnv(t)
	oneFile(e)
	e.ag.On("forward_messages", forwards())
	e.steps(2) // ingest and metadata
	it := e.item(10, 0)
	if it.Step != "publish" {
		t.Fatalf("%+v", it)
	}
	// The process died right after it marked the forward and before it learned
	// the outcome: the mark is in the database, nothing else.
	if f, err := e.st.BeginFlight(context.Background(), it.ID, "forward", e.clk.Now()); err != nil || f != store.FlightGo {
		t.Fatalf("%v %v", f, err)
	}
	e.build() // restart
	e.steps(5)
	if e.ag.Count("forward_messages") != 0 {
		t.Fatal("a write that may have happened was made again")
	}
	if got := e.item(10, 0); got.State != store.StateUncertain {
		t.Fatalf("%+v", got)
	}
}

func TestATimeoutAfterTheStartMessageDoesNotSendItAgain(t *testing.T) {
	e := newEnv(t)
	botScript(e, fileMsg(103, "x.mkv", 1, "x"))
	e.ag.On("send_message", func(fakeagent.Args) (any, error) {
		return nil, &tg.Error{Code: tg.CodeTimeout, Message: "no reply"}
	})
	e.steps(12)
	if e.ag.Count("send_message") != 1 || e.item(20, 0).State != store.StateUncertain {
		t.Fatalf("starts %d, %+v", e.ag.Count("send_message"), e.item(20, 0))
	}
}

func TestAnErrorThatCertainlyChangedNothingMayBeRetriedLater(t *testing.T) {
	e := newEnv(t)
	oneFile(e)
	n := 0
	e.ag.On("forward_messages", func(fakeagent.Args) (any, error) {
		if n++; n == 1 {
			return nil, &tg.Error{Code: tg.CodeNotReached, Message: "nobody serves it"}
		}
		return map[string]any{"ok": true, "new_message_ids": []int{9}}, nil
	})
	e.steps(14)
	if it := e.item(10, 0); it.State != store.StatePublished || n != 2 {
		t.Fatalf("%+v calls=%d", it, n)
	}
}

func TestRepeatedFailuresPauseTheSourceAndTheOperatorIsToldOnce(t *testing.T) {
	e := newEnv(t)
	e.ag.On("read_messages", func(fakeagent.Args) (any, error) {
		return nil, &tg.Error{Code: tg.CodeUnavailable, Message: "down"}
	})
	e.steps(8)
	src, _ := e.st.Source(context.Background(), e.src.ID)
	if src.State != "paused" || src.Failures < 5 || !src.ErrorNotified || src.LastError == "" {
		t.Fatalf("%+v", src)
	}
	calls := e.ag.Count("read_messages")
	e.steps(3)
	if e.ag.Count("read_messages") != calls {
		t.Fatal("a paused source kept reading")
	}
	resumed, err := e.st.SetSourceState(context.Background(), e.src.ID, "running")
	if err != nil || resumed.Failures != 0 || resumed.ErrorNotified {
		t.Fatalf("%+v %v", resumed, err)
	}
}
