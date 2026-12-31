package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/digital-shop/internal/bot"
	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/fakes"
	"github.com/mrjvadi/products/digital-shop/internal/i18n"
	"github.com/mrjvadi/products/digital-shop/internal/ports"
	"github.com/mrjvadi/products/digital-shop/internal/service"
	"github.com/mrjvadi/products/digital-shop/internal/store"
)

func setup(premium bool) (*bot.Bot, *fakes.FakeTelegram, *fakes.FakePayments, *service.Service) {
	st := store.NewMemory()
	st.PutInstance(domain.Instance{ID: "shop-a", OwnerID: 1, Plan: domain.PlanPaid})
	for _, l := range st.Listings("shop-a") {
		sku, _ := domain.SKUByID(l.SKUID)
		l.PriceVerified = true // local sample price confirmation
		l.Enabled = sku.Category == domain.CatStars || sku.Category == domain.CatPremium
		_ = st.SaveListing(l)
	}
	pay := fakes.NewFakePayments()
	svc := service.New(service.Config{Store: st, Payments: pay,
		Supplier: fakes.NewMockSupplier(), Bus: &fakes.FakeBus{}, BotPay: fakes.FakeBotPay{Paid: true}})
	tg := &fakes.FakeTelegram{}
	return bot.New(svc, tg, premium), tg, pay, svc
}

func upd(id int64, cb, text string) bot.Update {
	u := bot.Update{ID: id, InstanceID: "shop-a", ChatID: 10, UserID: 99, Lang: i18n.FA, Text: text}
	if cb != "" {
		u.CallbackID = "cb"
		u.Callback = cb
		u.MessageID = 1
	}
	return u
}

// findCB returns the last button callback with the prefix, as a user
// tapping the freshest page would send it.
func findCB(tg *fakes.FakeTelegram, prefix string) string {
	found := ""
	for _, msgs := range [][]ports.Message{tg.Sent, tg.Edited} {
		for _, m := range msgs {
			for _, row := range m.Buttons {
				for _, btn := range row {
					if strings.HasPrefix(btn.CallbackData, prefix) {
						found = btn.CallbackData
					}
				}
			}
		}
	}
	return found
}

func TestNavigationEditsAndAnswerFirst(t *testing.T) {
	b, tg, _, _ := setup(false)
	ctx := context.Background()
	b.Handle(ctx, upd(1, "", "/start"))
	b.Handle(ctx, upd(2, "cat:stars", ""))
	b.Handle(ctx, upd(3, "home", ""))
	// answerCallbackQuery before the edit it belongs to.
	if len(tg.Calls) < 3 || tg.Calls[1] != "answer" || tg.Calls[2] != "edit" {
		t.Fatalf("want send,answer,edit,... got %v", tg.Calls)
	}
	if len(tg.Sent) != 1 {
		t.Fatalf("navigation must edit, not send new messages; sent=%d", len(tg.Sent))
	}
}

func TestFullPurchaseReceiptIsNewMessage(t *testing.T) {
	b, tg, pay, svc := setup(false)
	ctx := context.Background()
	b.Handle(ctx, upd(1, "", "/start"))
	b.Handle(ctx, upd(2, "cat:stars", ""))
	b.Handle(ctx, upd(3, "sku:stars-100", ""))
	b.Handle(ctx, upd(4, "", "@alice"))
	confirm := findCB(tg, "confirm:")
	if confirm == "" || confirm == "confirm" {
		t.Fatal("confirm button must carry a one-time token")
	}
	b.Handle(ctx, upd(5, confirm, ""))
	orders := svc.BuyerOrders("shop-a", 99)
	if len(orders) != 1 {
		t.Fatalf("want 1 order, got %d", len(orders))
	}
	// "I paid" before payment settles: edit with retry, no receipt.
	paid := findCB(tg, "paid:")
	if paid == "" || strings.Contains(paid, orders[0].ID) {
		t.Fatalf("paid button must carry a token, not the order id: %q", paid)
	}
	b.Handle(ctx, upd(6, paid, ""))
	for _, m := range tg.Sent {
		if strings.Contains(m.Text, "رسید") {
			t.Fatal("receipt sent before payment confirmed")
		}
	}
	pay.MarkPaid("shop-a", orders[0].ID)
	b.Handle(ctx, upd(7, paid, ""))
	found := false
	for _, m := range tg.Sent {
		if strings.Contains(m.Text, "رسید خرید") {
			found = true
		}
	}
	if !found {
		t.Fatal("receipt must arrive as a new message")
	}
	// Duplicate update replay: nothing happens twice.
	before := len(tg.Calls)
	b.Handle(ctx, upd(7, paid, ""))
	if len(tg.Calls) != before {
		t.Fatal("duplicate update_id must be deduped")
	}
}

func TestForgedCallbackRefused(t *testing.T) {
	b, tg, _, svc := setup(false)
	ctx := context.Background()
	b.Handle(ctx, upd(1, "", "/start"))
	// Confirm without going through the wizard; paid for a fake order;
	// unknown action. None may create an order.
	b.Handle(ctx, upd(2, "confirm", ""))
	b.Handle(ctx, upd(3, "paid:ord_fake", ""))
	b.Handle(ctx, upd(4, "admin:delete-all", ""))
	if len(svc.BuyerOrders("shop-a", 99)) != 0 {
		t.Fatal("forged callbacks created an order")
	}
	stale := 0
	for _, m := range tg.Edited {
		if strings.Contains(m.Text, "قدیمی") {
			stale++
		}
	}
	if stale == 0 {
		t.Fatal("forged callbacks should get the stale-menu reply")
	}
}

func TestPremiumStyleFallback(t *testing.T) {
	b, tg, _, _ := setup(true)
	tg.FailStyled = true // API rejects button style
	ctx := context.Background()
	b.Handle(ctx, upd(1, "", "/start"))
	b.Handle(ctx, upd(2, "cat:gift", "")) // empty category page still edits
	b.Handle(ctx, upd(3, "cat:stars", ""))
	b.Handle(ctx, upd(4, "sku:stars-50", ""))
	b.Handle(ctx, upd(5, "", "@alice")) // confirm page has styled primary button
	// Fallback must have delivered a plain version of the confirm page.
	found := false
	for _, m := range tg.Sent {
		if strings.Contains(m.Text, "تأیید خرید") {
			found = true
			for _, row := range m.Buttons {
				for _, btn := range row {
					if btn.Style != "" {
						t.Fatal("fallback message still styled")
					}
				}
			}
		}
	}
	if !found {
		t.Fatal("premium fallback did not deliver the confirm page")
	}
}

func TestEnglishFlow(t *testing.T) {
	b, tg, _, _ := setup(false)
	u := upd(1, "", "/start")
	u.Lang = i18n.EN
	b.Handle(context.Background(), u)
	if !strings.Contains(tg.Sent[0].Text, "Digital Shop") {
		t.Fatalf("en home expected, got %q", tg.Sent[0].Text)
	}
}
