package bot_test

import (
	"context"
	"strings"
	"testing"
)

// Court group B: a stale confirm must not confirm a different
// purchase, cancel mid-payment must not fake a refund, and buying
// for yourself must be one tap.

func TestStaleConfirmDoesNotConfirmOtherPurchase(t *testing.T) {
	b, tg, _, svc := setup(false)
	ctx := context.Background()
	b.Handle(ctx, upd(1, "", "/start"))
	b.Handle(ctx, upd(2, "sku:stars-50", ""))
	b.Handle(ctx, upd(3, "", "@alice"))
	staleConfirm := findCB(tg, "confirm:")
	// User abandons that and starts a different purchase.
	b.Handle(ctx, upd(4, "cancel", ""))
	b.Handle(ctx, upd(5, "sku:stars-500", ""))
	b.Handle(ctx, upd(6, "", "@bobby"))
	freshConfirm := findCB(tg, "confirm:")
	if freshConfirm == staleConfirm {
		t.Fatal("each quote must get its own confirm token")
	}
	// Tapping the OLD confirm button: no order for either purchase.
	b.Handle(ctx, upd(7, staleConfirm, ""))
	b.Handle(ctx, upd(8, "confirm", "")) // legacy token-less button
	if n := len(svc.BuyerOrders("shop-a", 99)); n != 0 {
		t.Fatalf("stale confirm created %d orders", n)
	}
	// The fresh confirm still works, exactly once.
	b.Handle(ctx, upd(9, freshConfirm, ""))
	b.Handle(ctx, upd(10, freshConfirm, ""))
	if n := len(svc.BuyerOrders("shop-a", 99)); n != 1 {
		t.Fatalf("fresh confirm orders = %d, want 1", n)
	}
}

func TestCancelMidPaymentKeepsOrderAndWarns(t *testing.T) {
	b, tg, pay, svc := setup(false)
	ctx := context.Background()
	b.Handle(ctx, upd(1, "", "/start"))
	b.Handle(ctx, upd(2, "sku:stars-100", ""))
	b.Handle(ctx, upd(3, "", "@alice"))
	b.Handle(ctx, upd(4, findCB(tg, "confirm:"), ""))
	orders := svc.BuyerOrders("shop-a", 99)
	if len(orders) != 1 {
		t.Fatalf("orders = %d", len(orders))
	}
	// Payment page: warning present, no cancel button anywhere on it.
	payPage := tg.Edited[len(tg.Edited)-1]
	if !strings.Contains(payPage.Text, "برنمی‌گردد") {
		t.Fatalf("payment page must warn paid money does not come back, got %q", payPage.Text)
	}
	for _, row := range payPage.Buttons {
		for _, btn := range row {
			if btn.CallbackData == "cancel" {
				t.Fatal("payment page must not offer cancel")
			}
		}
	}
	paid := findCB(tg, "paid:")
	// A stale cancel button from an older message: order survives,
	// warning shown, payment check still reachable.
	b.Handle(ctx, upd(5, "cancel", ""))
	warn := tg.Edited[len(tg.Edited)-1]
	if !strings.Contains(warn.Text, "برنمی‌گردد") || strings.Contains(warn.Text, "لغو شد") {
		t.Fatalf("mid-payment cancel must warn, not claim cancelled: %q", warn.Text)
	}
	// Orders page keeps a check-payment path for the current order.
	b.Handle(ctx, upd(6, "orders", ""))
	if findCB(tg, "paid:") != paid {
		t.Fatal("orders page must keep the current order payment check")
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
		t.Fatal("order must still deliver after a mid-payment cancel tap")
	}
}

func TestForMyselfOneTapAndNoUsernameGuidance(t *testing.T) {
	b, tg, _, svc := setup(false)
	ctx := context.Background()
	me := upd(1, "", "/start")
	me.Username = "carol"
	b.Handle(ctx, me)
	u := upd(2, "sku:premium-3m", "")
	u.Username = "carol"
	b.Handle(ctx, u)
	page := tg.Edited[len(tg.Edited)-1]
	selfLabel := ""
	for _, row := range page.Buttons {
		for _, btn := range row {
			if btn.CallbackData == "self" {
				selfLabel = btn.Text
			}
		}
	}
	if !strings.Contains(selfLabel, "برای خودم") || !strings.Contains(selfLabel, "@carol") {
		t.Fatalf("recipient page must offer one-tap for-myself, got %q", selfLabel)
	}
	u = upd(3, "self", "")
	u.Username = "carol"
	b.Handle(ctx, u)
	confirmPage := tg.Edited[len(tg.Edited)-1]
	if !strings.Contains(confirmPage.Text, "@carol") {
		t.Fatalf("confirm page must show own username as recipient: %q", confirmPage.Text)
	}
	// Confirm button repeats the amount.
	amountOnButton := false
	for _, row := range confirmPage.Buttons {
		for _, btn := range row {
			if strings.HasPrefix(btn.CallbackData, "confirm:") && strings.Contains(btn.Text, "TON") {
				amountOnButton = true
			}
		}
	}
	if !amountOnButton {
		t.Fatal("confirm button must repeat the amount")
	}
	// Change recipient kills the old confirm token.
	oldConfirm := findCB(tg, "confirm:")
	b.Handle(ctx, upd(4, "change_recipient", ""))
	b.Handle(ctx, upd(5, oldConfirm, ""))
	if n := len(svc.BuyerOrders("shop-a", 99)); n != 0 {
		t.Fatalf("confirm after change-recipient created %d orders", n)
	}

	// No username on the account: guidance, not a dead end.
	b2, tg2, _, _ := setup(false)
	b2.Handle(ctx, upd(1, "", "/start"))
	b2.Handle(ctx, upd(2, "sku:stars-50", ""))
	b2.Handle(ctx, upd(3, "self", ""))
	guidance := tg2.Edited[len(tg2.Edited)-1]
	if !strings.Contains(guidance.Text, "نام کاربری ندارد") {
		t.Fatalf("no-username guidance expected, got %q", guidance.Text)
	}
}
