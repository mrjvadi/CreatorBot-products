package telegram

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/ai"
	"github.com/mrjvadi/products/ai-credit/internal/botpay"
	"github.com/mrjvadi/products/ai-credit/internal/ledger"
	"github.com/mrjvadi/products/ai-credit/internal/model"
	"github.com/mrjvadi/products/ai-credit/internal/service"
)

type fakeTransport struct {
	mu            sync.Mutex
	sent          []Message
	edited        []Message
	answered      []string
	nextID        int64
	rejectPremium bool
}

func (f *fakeTransport) Send(_ context.Context, msg Message) (int64, error) {
	if f.rejectPremium && hasPremium(msg.Keyboard) {
		return 0, ErrPremiumUnsupported
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextID++
	f.sent = append(f.sent, msg)
	return f.nextID, nil
}

func (f *fakeTransport) Edit(_ context.Context, _, _ int64, msg Message) error {
	if f.rejectPremium && hasPremium(msg.Keyboard) {
		return ErrPremiumUnsupported
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edited = append(f.edited, msg)
	return nil
}

func (f *fakeTransport) AnswerCallback(_ context.Context, id, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answered = append(f.answered, id)
	return nil
}

func hasPremium(kb Keyboard) bool {
	for _, row := range kb {
		for _, b := range row {
			if b.Style != "" || b.IconCustomEmojiID != "" {
				return true
			}
		}
	}
	return false
}

func setup(plan model.Plan) (*Handler, *fakeTransport, *ai.Mock) {
	mock := &ai.Mock{}
	svc := service.New(ledger.New(nil), mock)
	st := model.DefaultSettings("inst-a", plan, 99)
	svc.RegisterInstance(st)
	pay := botpay.NewMock()
	pay.Set(botpay.Subscription{InstanceID: "inst-a", Active: true, Plan: string(plan), PaidUntil: time.Now().Add(30 * 24 * time.Hour)})
	svc.Botpay = pay
	_ = svc.GrantMonthlyPool("inst-a", "2026-12")
	ft := &fakeTransport{}
	return New("inst-a", svc, ft), ft, mock
}

func TestNavigationEditsAnswerIsNewMessage(t *testing.T) {
	h, ft, _ := setup(model.PlanSingle)
	ctx := context.Background()
	h.Handle(ctx, Update{UpdateID: 1, ChatID: 7, UserID: 7, Text: "/start"})
	if len(ft.sent) != 1 {
		t.Fatalf("start should send one message, got %d", len(ft.sent))
	}
	// Navigation callback edits the same message, sends nothing new.
	h.Handle(ctx, Update{UpdateID: 2, ChatID: 7, UserID: 7, CallbackID: "c1", CallbackData: "a:bal", CallbackMsg: 1})
	if len(ft.sent) != 1 || len(ft.edited) != 1 {
		t.Fatalf("navigation must edit: sent=%d edited=%d", len(ft.sent), len(ft.edited))
	}
	if len(ft.answered) != 1 {
		t.Fatal("callback must be answered immediately")
	}
	// A question: loading message, then the answer as a NEW message.
	h.Handle(ctx, Update{UpdateID: 3, ChatID: 7, UserID: 7, Text: "سلام"})
	found := false
	for _, m := range ft.sent {
		if strings.Contains(m.Text, "پاسخ نمونه") {
			found = true
		}
	}
	if !found {
		t.Fatal("AI answer must arrive as a new lasting message")
	}
	// Duplicate update id is dropped entirely.
	before := len(ft.sent) + len(ft.edited)
	h.Handle(ctx, Update{UpdateID: 3, ChatID: 7, UserID: 7, Text: "سلام"})
	if len(ft.sent)+len(ft.edited) != before {
		t.Fatal("duplicate update must be ignored")
	}
}

func TestForgedCallbackDoesNothing(t *testing.T) {
	h, ft, mock := setup(model.PlanFree)
	ctx := context.Background()
	for i, data := range []string{
		"a:tier:image",            // tier not allowed on free plan
		"a:pay:999999",            // invented action with a price
		"tier:chat_pro",           // missing prefix
		"a:hist:-5",               // invalid page
		strings.Repeat("a:x", 40), // oversized
	} {
		h.Handle(ctx, Update{
			UpdateID: int64(10 + i), ChatID: 7, UserID: 7,
			CallbackID: "c", CallbackData: data, CallbackMsg: 1,
		})
	}
	if mock.Calls.Load() != 0 {
		t.Fatal("forged callbacks must never reach the provider")
	}
	if bal := h.Svc.Balances("inst-a", 7)[model.TierChatLight]; bal != 5 {
		t.Fatalf("forged callbacks changed balance: %d, want 5 (untouched quota)", bal)
	}
	if len(ft.answered) != 5 {
		t.Fatal("every callback, even forged, gets an immediate answer")
	}
}

func findCallback(msgs []Message, prefix string) string {
	for _, m := range msgs {
		for _, row := range m.Keyboard {
			for _, b := range row {
				if strings.HasPrefix(b.CallbackData, prefix) {
					return b.CallbackData
				}
			}
		}
	}
	return ""
}

func TestErrorEditsWithRetryAndRetryChargesOnce(t *testing.T) {
	h, ft, mock := setup(model.PlanSingle)
	ctx := context.Background()
	mock.Fail = true
	h.Handle(ctx, Update{UpdateID: 1, ChatID: 7, UserID: 7, Text: "سلام"})
	retry := findCallback(ft.edited, "a:retry:")
	if retry == "" {
		t.Fatal("provider error must edit in place with a tokenised retry button")
	}
	balAfterFail := h.Svc.Balances("inst-a", 7)[model.TierChatLight]
	mock.Fail = false
	// Tapping retry only shows the confirmation (with the cost);
	// nothing is charged until the user confirms.
	h.Handle(ctx, Update{UpdateID: 2, ChatID: 7, UserID: 7, CallbackID: "r1", CallbackData: retry, CallbackMsg: 1})
	if bal := h.Svc.Balances("inst-a", 7)[model.TierChatLight]; bal != balAfterFail {
		t.Fatalf("retry tap charged before confirmation: %d, want %d", bal, balAfterFail)
	}
	ok := findCallback(ft.edited, "a:retryok:")
	if ok == "" {
		t.Fatal("retry confirmation must offer a confirm button")
	}
	h.Handle(ctx, Update{UpdateID: 3, ChatID: 7, UserID: 7, CallbackID: "r2", CallbackData: ok, CallbackMsg: 1})
	if bal := h.Svc.Balances("inst-a", 7)[model.TierChatLight]; bal != balAfterFail-1 {
		t.Fatalf("retry balance = %d, want %d (charged once total)", bal, balAfterFail-1)
	}
	// Double tap / replay of the same confirm: no second charge.
	h.Handle(ctx, Update{UpdateID: 4, ChatID: 7, UserID: 7, CallbackID: "r3", CallbackData: ok, CallbackMsg: 1})
	if bal := h.Svc.Balances("inst-a", 7)[model.TierChatLight]; bal != balAfterFail-1 {
		t.Fatalf("replayed retry confirm charged again: %d", bal)
	}
}

func TestPremiumFallback(t *testing.T) {
	h, ft, _ := setup(model.PlanSingle)
	st, _ := h.Svc.Settings("inst-a")
	st.Premium = true
	h.Svc.RegisterInstance(st)
	ft.rejectPremium = true
	h.Handle(context.Background(), Update{UpdateID: 1, ChatID: 7, UserID: 7, Text: "/start"})
	if len(ft.sent) != 1 {
		t.Fatalf("premium rejection must fall back to plain send, sent=%d", len(ft.sent))
	}
	if hasPremium(ft.sent[0].Keyboard) {
		t.Fatal("fallback message must be plain")
	}
}

func TestLanguageSwitchFaEn(t *testing.T) {
	h, ft, _ := setup(model.PlanSingle)
	ctx := context.Background()
	h.Handle(ctx, Update{UpdateID: 1, ChatID: 7, UserID: 7, CallbackID: "c", CallbackData: "a:lang:en", CallbackMsg: 1})
	last := ft.edited[len(ft.edited)-1]
	if !strings.Contains(last.Text, "AI Assistant") {
		t.Fatalf("english home expected, got: %s", last.Text)
	}
}
