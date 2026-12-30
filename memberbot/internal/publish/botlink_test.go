package publish

import (
	"context"
	"errors"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	publisherv1 "github.com/mrjvadi/platform-contracts/publisher/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

// A "bot:" link counts in a group as much as in a channel, a join request
// approved through it included; a publisher link stays channel-only.
func TestJoinsThroughAShowingBotsLinkAreReported(t *testing.T) {
	r := newRig(t)
	u := tg.User{ID: 500}
	up := joinUpdate(publisherv1.BotLinkName(5, 9), u, "left", "member")
	up.Chat.Type = "supergroup"
	up.ViaJoinRequest = true
	r.a.OnChatMember(up)
	leave := joinUpdate("", u, "member", "left")
	leave.Chat.Type = "supergroup"
	r.a.OnChatMember(leave)
	pub := joinUpdate(publisherv1.LinkName(5, -1001), tg.User{ID: 501}, "left", "member")
	pub.Chat.Type = "supergroup"
	r.a.OnChatMember(pub)
	j := r.pub.take(publisherv1.SubjJoin)
	if len(j) != 2 {
		t.Fatalf("joins %v", j)
	}
	in, out := j[0].(publisherv1.Join), j[1].(publisherv1.Join)
	if in.Campaign != 5 || in.Chat != 9 || in.Left || !out.Left || out.Link != publisherv1.BotLinkName(5, 9) || in.Validate() != nil {
		t.Fatalf("%+v %+v", in, out)
	}
}

func TestALinkReplyNamesItsMakerAndARateLimitSaysHowLong(t *testing.T) {
	r := newRig(t)
	r.a.name = func() string { return "pool_one_bot" }
	h := &Hub{}
	h.Add(r.a)
	req := memberv1.LinkCreateRequest{Caller: "ads", ChatID: -2002, Name: publisherv1.BotLinkName(1, 2)}
	for range 2 {
		rep, err := h.CreateLink(context.Background(), req)
		if err != nil || rep.Bot != "pool_one_bot" {
			t.Fatalf("%+v %v", rep, err)
		}
	}
	err := mapTG(&tg.APIError{Code: 429, RetryAfter: 37 * time.Second})
	var e *errorsv1.Error
	if !errors.As(err, &e) || e.Code != errorsv1.CodeResourceExhausted || e.Details[memberv1.DetailRetryAfter] != "37" {
		t.Fatalf("%v", err)
	}
}

type queued struct {
	keys []string
	sent []publisherv1.Join
}

func (q *queued) Add(_, key string, payload any, _ bool) error {
	q.keys, q.sent = append(q.keys, key), append(q.sent, payload.(publisherv1.Join))
	return nil
}

// Joins and leaves are money: they go to the durable queue, in the chat's
// order, not out as plain events.
func TestJoinsAndLeavesAreQueuedUntilConfirmed(t *testing.T) {
	r := newRig(t)
	q := &queued{}
	r.a.joins = q
	u := tg.User{ID: 500}
	r.a.OnChatMember(joinUpdate(publisherv1.BotLinkName(5, 9), u, "left", "member"))
	r.a.OnChatMember(joinUpdate("", u, "member", "left"))
	if len(q.sent) != 2 || q.sent[0].Left || !q.sent[1].Left || q.keys[0] != q.keys[1] || q.sent[0].At.IsZero() {
		t.Fatalf("%v %+v", q.keys, q.sent)
	}
	if len(r.pub.take(publisherv1.SubjJoin)) != 0 {
		t.Fatal("published as well")
	}
}

func TestARefusalForTooManyLinksIsTold(t *testing.T) {
	for desc, want := range map[string]bool{
		"Bad Request: INVITE_LINKS_TOO_MUCH":     true,
		"Bad Request: too many invite links":     true,
		"Bad Request: invite link limit reached": true,
		"Bad Request: not enough rights":         false,
		"Bad Request: chat not found":            false,
	} {
		if got := linkLimit(&tg.APIError{Code: 400, Description: desc}); got != want {
			t.Errorf("%q: %v", desc, got)
		}
	}
	if linkLimit(&tg.APIError{Code: 429, Description: "Too Many Requests"}) {
		t.Error("a rate limit is not a cap")
	}
}
