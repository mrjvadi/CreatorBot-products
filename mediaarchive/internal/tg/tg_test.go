package tg

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	tgagentv1 "github.com/mrjvadi/platform-contracts/tgagent/v1"
)

func TestAWriteFailureIsMaybeExecutedOnlyWhenItsFateIsUnknown(t *testing.T) {
	cases := map[string]struct {
		err   error
		maybe bool
	}{
		"timeout":       {errorsv1.Wrap(errorsv1.CodeDeadlineExceeded, "no reply", context.DeadlineExceeded), true},
		"transport":     {errorsv1.Wrap(errorsv1.CodeUnavailable, "calling", errors.New("conn reset")), true},
		"internal":      {errorsv1.New(errorsv1.CodeInternal, "boom"), true},
		"no responders": {errorsv1.Wrap(errorsv1.CodeUnavailable, "nobody", nats.ErrNoResponders), false},
		"flood":         {errorsv1.New(errorsv1.CodeResourceExhausted, "wait").WithReason(CodeFloodWait).WithDetail(tgagentv1.DetailRetryAfter, "42"), false},
		"policy":        {errorsv1.New(errorsv1.CodePermissionDenied, "no").WithReason(CodePolicyRefused), false},
		"telegram":      {errorsv1.New(errorsv1.CodeFailedPrecondition, "rejected").WithReason(CodeTelegram), false},
		"not found":     {errorsv1.New(errorsv1.CodeNotFound, "gone").WithReason(CodeNotFound), false},
	}
	for name, c := range cases {
		if got := MaybeExecuted(classify(c.err)); got != c.maybe {
			t.Errorf("%s: maybe=%v want %v", name, got, c.maybe)
		}
	}
}

func TestAFloodWaitCarriesHowLongToWait(t *testing.T) {
	err := classify(errorsv1.New(errorsv1.CodeResourceExhausted, "wait").WithReason(CodeFloodWait).WithDetail(tgagentv1.DetailRetryAfter, "42"))
	if d, ok := IsFlood(err); !ok || d != 42*time.Second {
		t.Fatalf("%v %v", d, ok)
	}
}

func TestOnlyTheForwardsRestrictedRefusalCountsAsProtected(t *testing.T) {
	if !IsProtected(&Error{Code: CodeTelegram, Message: "Telegram rejected the request: CHAT_FORWARDS_RESTRICTED"}) {
		t.Error("restricted not detected")
	}
	if IsProtected(&Error{Code: CodeTelegram, Message: "Telegram rejected the request: PEER_ID_INVALID"}) || IsProtected(errors.New("x")) {
		t.Error("something else counts as protected")
	}
}

type canned struct{ res string }

func (c canned) Call(context.Context, string, string, any) (json.RawMessage, error) {
	return json.RawMessage(c.res), nil
}

func TestTheAccountReadsToolResultsAsTgagentShapesThem(t *testing.T) {
	a := Account{C: canned{`{"messages":[{"id":5,"text":"hi","media":{"type":"video","filename":"a.mkv","size":9,"mime":"video/mp4"},
		"reply_markup":{"kind":"inline","rows":[[{"row":0,"col":0,"text":"ok","kind":"callback"}]]}}]}`}}
	ms, err := a.ReadMessages(context.Background(), "@x", 10, 0, 0)
	if err != nil || len(ms) != 1 || !ms[0].IsFile() || ms[0].Media.Filename != "a.mkv" || len(ms[0].Buttons()) != 1 {
		t.Fatalf("%+v %v", ms, err)
	}
	w := Account{C: canned{`{"timed_out":true}`}}
	if m, err := w.WaitFor(context.Background(), "@x", 1, 5); m != nil || err != nil {
		t.Fatalf("%v %v", m, err)
	}
	f := Account{C: canned{`{"ok":true,"new_message_ids":[7,8]}`}}
	if ids, err := f.Forward(context.Background(), "@a", "-1", []int{1}); err != nil || len(ids) != 2 {
		t.Fatalf("%v %v", ids, err)
	}
}
