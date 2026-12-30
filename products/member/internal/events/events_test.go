package events_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/events"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

const chat = int64(-100)

var t0 = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

type fakeCache struct{ seen []tg.ChatMemberUpdated }

func (f *fakeCache) OnChatMember(u tg.ChatMemberUpdated) { f.seen = append(f.seen, u) }

func setup(t *testing.T) (*events.Handler, *store.Store, *fakeCache) {
	t.Helper()
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_E")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if _, err := st.Observe(context.Background(), store.Observation{ChatID: chat, Title: "C", OK: true, By: 1, At: t0}); err != nil {
		t.Fatal(err)
	}
	c := &fakeCache{}
	return events.New(st, c, func() time.Time { return t0 }, slog.New(slog.NewTextHandler(io.Discard, nil))), st, c
}

func change(chatID, user int64, old, next, linkName string) tg.ChatMemberUpdated {
	u := tg.ChatMemberUpdated{Chat: tg.Chat{ID: chatID}, Date: t0.Unix(),
		OldChatMember: tg.ChatMember{Status: old, User: tg.User{ID: user}}, NewChatMember: tg.ChatMember{Status: next, User: tg.User{ID: user}}}
	if linkName != "" {
		u.InviteLink = &tg.ChatInviteLink{Name: linkName}
	}
	return u
}

func today(t *testing.T, st *store.Store, c int64) store.DayCount {
	t.Helper()
	m, err := st.Today(context.Background(), t0)
	if err != nil {
		t.Fatal(err)
	}
	return m[c]
}

// M8
func TestJoinsAndLeavesAreCountedPerChannelAndPerInviteLink(t *testing.T) {
	h, st, cache := setup(t)
	ctx := context.Background()
	h.OnChatMember(ctx, change(chat, 7, "left", "member", "ads"))
	h.OnChatMember(ctx, change(chat, 8, "left", "member", ""))
	h.OnChatMember(ctx, change(chat, 7, "member", "left", ""))
	h.OnChatMember(ctx, change(chat, 8, "member", "administrator", "")) // not a join, not a leave
	if d := today(t, st, chat); d.Joined != 2 || d.Left != 1 {
		t.Fatal(d)
	}
	links, _ := st.LinkTotals(ctx, 1, t0)
	if len(links) != 1 || links[0].Name != "ads" || links[0].Joined != 1 {
		t.Fatal(links)
	}
	if len(cache.seen) != 4 {
		t.Fatal("every event must reach the cache", len(cache.seen))
	}
}

// M2, M8
func TestAJoinRequestIsRememberedCountedOnceAndForgottenWhenTheUserGetsIn(t *testing.T) {
	h, st, _ := setup(t)
	ctx := context.Background()
	req := tg.ChatJoinRequest{Chat: tg.Chat{ID: chat}, From: tg.User{ID: 7}, Date: t0.Unix()}
	h.OnJoinRequest(ctx, req)
	h.OnJoinRequest(ctx, req)
	if d := today(t, st, chat); d.Requested != 1 {
		t.Fatal("a repeated request was counted twice", d)
	}
	if has, _ := st.HasRequest(ctx, chat, 7, t0.Add(-time.Hour)); !has {
		t.Fatal("request not remembered")
	}
	h.OnChatMember(ctx, change(chat, 7, "left", "member", ""))
	if has, _ := st.HasRequest(ctx, chat, 7, t0.Add(-time.Hour)); has {
		t.Fatal("the request outlived the join")
	}
}

// M2
func TestARequestIsForgottenWhenTheUserLeavesOrIsKicked(t *testing.T) {
	for _, next := range []string{"left", "kicked"} {
		h, st, _ := setup(t)
		ctx := context.Background()
		h.OnJoinRequest(ctx, tg.ChatJoinRequest{Chat: tg.Chat{ID: chat}, From: tg.User{ID: 7}, Date: t0.Unix()})
		h.OnChatMember(ctx, change(chat, 7, "left", next, ""))
		if has, _ := st.HasRequest(ctx, chat, 7, t0.Add(-time.Hour)); has {
			t.Errorf("%s: the request was kept", next)
		}
	}
}

// M5
func TestEventsOfAChatThatIsNotOursChangeNothing(t *testing.T) {
	h, st, cache := setup(t)
	ctx := context.Background()
	h.OnChatMember(ctx, change(-999, 7, "left", "member", "ads"))
	h.OnJoinRequest(ctx, tg.ChatJoinRequest{Chat: tg.Chat{ID: -999}, From: tg.User{ID: 7}, Date: t0.Unix()})
	if d := today(t, st, -999); d != (store.DayCount{}) {
		t.Fatal(d)
	}
	if has, _ := st.HasRequest(ctx, -999, 7, t0.Add(-time.Hour)); has || len(cache.seen) != 0 {
		t.Fatal("an event of a stranger chat was used")
	}
}

func TestAnUpdateWithAnUnknownStatusIsIgnored(t *testing.T) {
	h, st, cache := setup(t)
	h.OnChatMember(context.Background(), change(chat, 7, "left", "something_new", ""))
	if d := today(t, st, chat); d != (store.DayCount{}) || len(cache.seen) != 0 {
		t.Fatal(d)
	}
}
