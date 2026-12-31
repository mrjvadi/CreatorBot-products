package telegram

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/ai-credit/internal/model"
)

// Court group B: a stale retry button must never charge, a new chat
// must confirm before clearing memory, and there must be a visible
// way to buy/get credit.

func TestStaleRetryChargesNothing(t *testing.T) {
	h, ft, mock := setup(model.PlanSingle)
	ctx := context.Background()
	mock.Fail = true
	h.Handle(ctx, Update{UpdateID: 1, ChatID: 7, UserID: 7, Text: "سؤال اول"})
	retry := findCallback(ft.edited, "a:retry:")
	if retry == "" {
		t.Fatal("retry button expected")
	}
	// User asks something else successfully; the old retry button is
	// now stale and must not re-ask the latest question.
	mock.Fail = false
	h.Handle(ctx, Update{UpdateID: 2, ChatID: 7, UserID: 7, Text: "سؤال دوم"})
	bal := h.Svc.Balances("inst-a", 7)[model.TierChatLight]
	calls := mock.Calls.Load()
	for i, data := range []string{retry, "a:retry", "a:retryok:0123456789abcdef"} {
		h.Handle(ctx, Update{UpdateID: int64(10 + i), ChatID: 7, UserID: 7,
			CallbackID: "stale", CallbackData: data, CallbackMsg: 1})
	}
	if got := h.Svc.Balances("inst-a", 7)[model.TierChatLight]; got != bal {
		t.Fatalf("stale retry charged: balance %d, want %d", got, bal)
	}
	if mock.Calls.Load() != calls {
		t.Fatal("stale retry reached the provider")
	}
	last := ft.edited[len(ft.edited)-1]
	if !strings.Contains(last.Text, "قدیمی") {
		t.Fatalf("stale retry must show the stale-menu note, got %q", last.Text)
	}
	if findCallback([]Message{last}, "a:home") == "" {
		t.Fatal("stale reply must offer Home")
	}
}

func TestNewChatConfirmsAndKeepsAnswer(t *testing.T) {
	h, ft, mock := setup(model.PlanSingle)
	ctx := context.Background()
	h.Handle(ctx, Update{UpdateID: 1, ChatID: 7, UserID: 7, Text: "سؤال یک"})
	h.Handle(ctx, Update{UpdateID: 2, ChatID: 7, UserID: 7, Text: "سؤال دو"})
	if mock.HistoryLen.Load() == 0 {
		t.Fatal("second question should carry conversation history")
	}
	sentBefore, editedBefore := len(ft.sent), len(ft.edited)
	h.Handle(ctx, Update{UpdateID: 3, ChatID: 7, UserID: 7, CallbackID: "n1",
		CallbackData: "a:new", CallbackMsg: 99})
	// Confirmation is a NEW message; the lasting answer is not edited.
	if len(ft.sent) != sentBefore+1 || len(ft.edited) != editedBefore {
		t.Fatalf("new chat must send a confirmation, not edit the answer: sent %d->%d edited %d->%d",
			sentBefore, len(ft.sent), editedBefore, len(ft.edited))
	}
	confirm := ft.sent[len(ft.sent)-1]
	if !strings.Contains(confirm.Text, "حافظه") || !strings.Contains(confirm.Text, "پاک می‌شه") {
		t.Fatalf("confirmation must say memory will be cleared, got %q", confirm.Text)
	}
	cancel := findCallback([]Message{confirm}, "a:newcancel:")
	// Cancel: memory survives.
	h.Handle(ctx, Update{UpdateID: 4, ChatID: 7, UserID: 7, CallbackID: "n2",
		CallbackData: cancel, CallbackMsg: int64(sentBefore + 1)})
	h.Handle(ctx, Update{UpdateID: 5, ChatID: 7, UserID: 7, Text: "سؤال سه"})
	if mock.HistoryLen.Load() == 0 {
		t.Fatal("cancelled new chat must keep conversation memory")
	}
	// Confirm path: memory is cleared only after the explicit yes.
	h.Handle(ctx, Update{UpdateID: 6, ChatID: 7, UserID: 7, CallbackID: "n3",
		CallbackData: "a:new", CallbackMsg: 99})
	confirm = ft.sent[len(ft.sent)-1]
	yes := findCallback([]Message{confirm}, "a:newok:")
	h.Handle(ctx, Update{UpdateID: 7, ChatID: 7, UserID: 7, CallbackID: "n4",
		CallbackData: yes, CallbackMsg: int64(len(ft.sent))})
	h.Handle(ctx, Update{UpdateID: 8, ChatID: 7, UserID: 7, Text: "سؤال چهار"})
	if mock.HistoryLen.Load() != 0 {
		t.Fatal("confirmed new chat must clear conversation memory")
	}
	// Replay of the same yes: stale, no effect.
	editedBefore = len(ft.edited)
	h.Handle(ctx, Update{UpdateID: 9, ChatID: 7, UserID: 7, CallbackID: "n5",
		CallbackData: yes, CallbackMsg: int64(len(ft.sent))})
	if len(ft.edited) == editedBefore ||
		!strings.Contains(ft.edited[len(ft.edited)-1].Text, "قدیمی") {
		t.Fatal("replayed new-chat confirm must be stale")
	}
}

func TestBuyCreditPathFromHomeAndNoCredit(t *testing.T) {
	h, ft, _ := setup(model.PlanSingle)
	ctx := context.Background()
	h.Handle(ctx, Update{UpdateID: 1, ChatID: 7, UserID: 7, Text: "/start"})
	if findCallback(ft.sent, "a:buy") == "" {
		t.Fatal("home must offer buy/get credit")
	}
	h.Handle(ctx, Update{UpdateID: 2, ChatID: 7, UserID: 7, CallbackID: "b1",
		CallbackData: "a:buy", CallbackMsg: 1})
	page := ft.edited[len(ft.edited)-1]
	if !strings.Contains(page.Text, "صاحب") || findCallback([]Message{page}, "a:buyreq") == "" {
		t.Fatalf("buy page must explain and offer the owner request, got %q", page.Text)
	}
	bal := h.Svc.Balances("inst-a", 7)[model.TierChatLight]
	h.Handle(ctx, Update{UpdateID: 3, ChatID: 7, UserID: 7, CallbackID: "b2",
		CallbackData: "a:buyreq", CallbackMsg: 1})
	done := ft.edited[len(ft.edited)-1]
	if !strings.Contains(done.Text, "فرستاده شد") || !strings.Contains(done.Text, "هنوز اعتباری اضافه نشده") {
		t.Fatalf("request reply must be honest about no credit yet, got %q", done.Text)
	}
	// Owner (99 in setup) got exactly one note; balance untouched.
	ownerNotes := 0
	for _, m := range ft.sent {
		if m.ChatID == 99 {
			ownerNotes++
		}
	}
	if ownerNotes != 1 {
		t.Fatalf("owner notes = %d, want 1", ownerNotes)
	}
	if got := h.Svc.Balances("inst-a", 7)[model.TierChatLight]; got != bal {
		t.Fatal("credit request must not change balance by itself")
	}
	// Second request same day: no second owner spam.
	h.Handle(ctx, Update{UpdateID: 4, ChatID: 7, UserID: 7, CallbackID: "b3",
		CallbackData: "a:buyreq", CallbackMsg: 1})
	ownerNotes = 0
	for _, m := range ft.sent {
		if m.ChatID == 99 {
			ownerNotes++
		}
	}
	if ownerNotes != 1 {
		t.Fatalf("owner spammed: %d notes", ownerNotes)
	}
	if !strings.Contains(ft.edited[len(ft.edited)-1].Text, "قبلاً") {
		t.Fatal("repeat request must say it is already pending")
	}
}

func TestNoCreditErrorOffersBuyButton(t *testing.T) {
	h, ft, _ := setup(model.PlanSingle)
	ctx := context.Background()
	for i := 0; i < 6; i++ {
		h.Handle(ctx, Update{UpdateID: int64(i + 1), ChatID: 7, UserID: 7,
			Text: "سؤال شماره " + string(rune('a'+i))})
	}
	last := ft.edited[len(ft.edited)-1]
	if !strings.Contains(last.Text, "اعتبار") {
		t.Fatalf("expected no-credit error, got %q", last.Text)
	}
	if findCallback([]Message{last}, "a:buy") == "" {
		t.Fatal("no-credit page must offer buy/get credit, not a dead end")
	}
}
