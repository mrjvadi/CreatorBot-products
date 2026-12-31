package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/shop-support/internal/bot"
	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/mocks"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/service"
	"github.com/mrjvadi/products/shop-support/internal/store"
)

type fixture struct {
	bot    *bot.Bot
	svc    *service.Service
	sender *mocks.Sender
	pay    *mocks.PayEngine
	prod   domain.Product
	upd    int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	bus := &mocks.Bus{Plan: ports.Plan{Tier: "pro", MaxProducts: 500, MaxOrdersMonth: -1, Active: true}}
	pay := &mocks.PayEngine{}
	svc := service.New(store.NewMemory(), bus, mocks.PlanProvider{Bus: bus}, pay, mocks.Extractor{})
	sender := &mocks.Sender{}
	ctx := context.Background()
	cat, _ := svc.CreateCategory("shop-a", "دیجیتال", "Digital")
	prod, err := svc.CreateProduct(ctx, "shop-a", service.ProductInput{
		CategoryID: cat.ID, TitleFA: "اشتراک نمونه", TitleEN: "Sample",
		Price: 1000, Currency: "IRT", Stock: -1, Delivery: domain.DeliveryDigital, Publish: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = svc.AddStockItems("shop-a", prod.ID, []string{"CODE-1"})
	return &fixture{bot: bot.New(svc, sender), svc: svc, sender: sender, pay: pay, prod: prod}
}

func (f *fixture) tap(callback string) {
	f.upd++
	f.bot.Handle(context.Background(), bot.Update{
		UpdateID: f.upd, InstanceID: "shop-a", ChatID: 42, UserID: 42,
		LangCode: "fa", CallbackID: "cb", Callback: callback, MessageID: 100,
	})
}

func lastEdit(t *testing.T, f *fixture) ports.Message {
	t.Helper()
	if len(f.sender.Edited) == 0 {
		t.Fatal("expected an edit, got none")
	}
	return f.sender.Edited[len(f.sender.Edited)-1].Msg
}

func findCallback(msg ports.Message, prefix string) string {
	for _, row := range msg.Keyboard {
		for _, btn := range row {
			if strings.HasPrefix(btn.Callback, prefix) {
				return btn.Callback
			}
		}
	}
	return ""
}

// Navigation edits the same message; receipt/delivery are new messages;
// every callback is answered.
func TestEditVsNewMessageAndFullPurchase(t *testing.T) {
	f := newFixture(t)
	f.tap("v1:cats")
	f.tap("v1:cat:c1:0")
	f.tap("v1:prod:" + f.prod.ID)
	f.tap("v1:add:" + f.prod.ID)
	if len(f.sender.Sent) != 0 {
		t.Fatalf("navigation sent %d new messages, want edits only", len(f.sender.Sent))
	}
	if len(f.sender.Answered) != 4 {
		t.Fatalf("callbacks answered %d times, want 4", len(f.sender.Answered))
	}
	f.tap("v1:checkout")
	confirm := findCallback(lastEdit(t, f), "v1:confirm:")
	if confirm == "" {
		t.Fatal("checkout summary has no confirm button")
	}
	f.tap(confirm)
	paidBtn := findCallback(lastEdit(t, f), "v1:paid:")
	if paidBtn == "" {
		t.Fatal("payment step has no 'I have paid' button")
	}
	// Double-tap confirm: nonce consumed, no second order/payment.
	f.tap(confirm)
	if len(f.pay.Opened) != 1 {
		t.Fatalf("payment opened %d times on double tap", len(f.pay.Opened))
	}
	// Pay, then check: receipt + delivery arrive as NEW messages.
	orders := f.svc.Orders("shop-a", 42)
	f.pay.MarkPaid(orders[0].PayRef)
	before := len(f.sender.Sent)
	f.tap(paidBtn)
	if len(f.sender.Sent)-before != 2 {
		t.Fatalf("receipt+delivery should be 2 new messages, got %d", len(f.sender.Sent)-before)
	}
	if !strings.Contains(f.sender.Sent[before].Msg.Text, orders[0].ID) {
		t.Fatal("receipt does not carry the order id")
	}
	if !strings.Contains(f.sender.Sent[before+1].Msg.Text, "CODE-1") {
		t.Fatal("delivery does not carry the digital payload")
	}
}

// Forged callbacks (bad shape, price smuggling, unknown action, foreign
// product) must never act; they get the safe outdated-menu edit.
func TestForgedCallbacksRejected(t *testing.T) {
	f := newFixture(t)
	for _, forged := range []string{
		"v1:confirm:deadbeef",          // nonce never issued
		"v1:add:" + f.prod.ID + ":0",   // price smuggling attempt
		"v1:paid:o999",                 // nonexistent order
		"v1:drop_tables",               // unknown action
		"confirm:whatever",             // missing version
		"v1:add:../../etc",             // bad id characters
		strings.Repeat("v1:add:x", 20), // over 64 bytes
	} {
		f.tap(forged)
	}
	if len(f.svc.Orders("shop-a", 42)) != 0 {
		t.Fatal("forged callback created an order")
	}
	if len(f.pay.Opened) != 0 {
		t.Fatal("forged callback opened a payment")
	}
	lines, _, _ := f.svc.Cart("shop-a", 42)
	// Only a well-formed add may have landed; all of the above are invalid
	// shapes for add (extra arg / bad id / too long).
	if len(lines) != 0 {
		t.Fatalf("forged add landed in cart: %+v", lines)
	}
}

// Duplicate update delivery is deduped.
func TestDuplicateUpdateDeduped(t *testing.T) {
	f := newFixture(t)
	u := bot.Update{UpdateID: 55, InstanceID: "shop-a", ChatID: 42, UserID: 42,
		CallbackID: "cb", Callback: "v1:add:" + f.prod.ID, MessageID: 100}
	f.bot.Handle(context.Background(), u)
	f.bot.Handle(context.Background(), u)
	lines, _, _ := f.svc.Cart("shop-a", 42)
	if len(lines) != 1 || lines[0].Qty != 1 {
		t.Fatalf("duplicate update applied twice: %+v", lines)
	}
}

// Ticket flow: new-ticket prompt edits, confirmation is a new message,
// owner reply is a new message.
func TestTicketFlowMessages(t *testing.T) {
	f := newFixture(t)
	f.tap("v1:support")
	f.tap("v1:ticket_new")
	f.upd++
	f.bot.Handle(context.Background(), bot.Update{
		UpdateID: f.upd, InstanceID: "shop-a", ChatID: 42, UserID: 42,
		LangCode: "fa", Text: "مشکل پرداخت\nپرداخت کردم ولی تحویل نشد",
	})
	tickets := f.svc.Tickets("shop-a", 42)
	if len(tickets) != 1 {
		t.Fatalf("ticket not created: %+v", tickets)
	}
	if len(f.sender.Sent) != 1 {
		t.Fatalf("ticket confirmation should be 1 new message, got %d", len(f.sender.Sent))
	}
	f.bot.NotifyTicketReply(context.Background(), "shop-a", 42, tickets[0].ID, "حل شد")
	if len(f.sender.Sent) != 2 || !strings.Contains(f.sender.Sent[1].Msg.Text, "حل شد") {
		t.Fatal("owner reply was not a new durable message")
	}
}

// English buyer gets English text/buttons.
func TestEnglishUI(t *testing.T) {
	f := newFixture(t)
	f.bot.Handle(context.Background(), bot.Update{
		UpdateID: 1, InstanceID: "shop-a", ChatID: 5, UserID: 5, LangCode: "en", Text: "/start",
	})
	if len(f.sender.Sent) != 1 || !strings.Contains(f.sender.Sent[0].Msg.Text, "Welcome") {
		t.Fatalf("english welcome missing: %+v", f.sender.Sent)
	}
}
