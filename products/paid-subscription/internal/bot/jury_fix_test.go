package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/paid-subscription/internal/i18n"
	"github.com/mrjvadi/products/paid-subscription/internal/ports"
)

// Jury P0: after confirm, a real payment button with amount + paid-check.
func TestBuyShowsPaymentButtonAndPaidCheckActivates(t *testing.T) {
	b, tg, plan := fixture(t)
	ctx := context.Background()
	if err := b.HandleCallback(ctx, "c1", 42, 10, i18n.FA, b.Sign(42, "plan", plan.ID)); err != nil {
		t.Fatal(err)
	}
	confirm := tg.Edited[len(tg.Edited)-1]
	var buyData string
	for _, row := range confirm.Buttons {
		for _, btn := range row {
			if strings.Contains(btn.Text, "پرداخت") && strings.Contains(btn.Text, "100") {
				buyData = btn.CallbackData
			}
		}
	}
	if buyData == "" {
		t.Fatalf("confirm button must carry amount: %+v", confirm.Buttons)
	}
	if err := b.HandleCallback(ctx, "c2", 42, 10, i18n.FA, buyData); err != nil {
		t.Fatal(err)
	}
	pay := tg.Edited[len(tg.Edited)-1]
	var payURL, checkData string
	for _, row := range pay.Buttons {
		for _, btn := range row {
			if btn.URL != "" {
				payURL = btn.URL
				if !strings.Contains(btn.Text, "100") {
					t.Fatalf("pay button must carry amount: %q", btn.Text)
				}
			}
			if strings.Contains(btn.Text, "پرداخت کردم") {
				checkData = btn.CallbackData
			}
		}
	}
	if payURL == "" || checkData == "" {
		t.Fatalf("payment page dead end: url=%q check=%q text=%q", payURL, checkData, pay.Text)
	}
	// Not paid yet: stays on payment page with the pay button again.
	if err := b.HandleCallback(ctx, "c3", 42, 10, i18n.FA, checkData); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tg.Edited[len(tg.Edited)-1].Text, "تأیید نشده") {
		t.Fatalf("waiting text: %q", tg.Edited[len(tg.Edited)-1].Text)
	}
	orders := b.Store.Orders("inst-a")
	if len(orders) != 1 {
		t.Fatalf("orders=%d", len(orders))
	}
	b.Svc.Kit.(*ports.FakeKit).MarkPaid(orders[0].CheckoutRef)
	if err := b.HandleCallback(ctx, "c4", 42, 10, i18n.FA, checkData); err != nil {
		t.Fatal(err)
	}
	if len(tg.Sent) != 1 || !strings.Contains(tg.Sent[0].Text, "پرداختت تأیید شد") {
		t.Fatalf("receipt after paid-check: %+v", tg.Sent)
	}
}

// Jury: empty plans is explained, not a bare plans+home page.
func TestEmptyPlansExplained(t *testing.T) {
	b, tg, plan := fixture(t)
	plan.Active = false
	b.Store.PutPlan(plan)
	if err := b.HandleCallback(context.Background(), "c", 42, 10, i18n.FA, b.Sign(42, "plans", "0")); err != nil {
		t.Fatal(err)
	}
	last := tg.Edited[len(tg.Edited)-1]
	if !strings.Contains(last.Text, "پلنی برای فروش فعال نیست") {
		t.Fatalf("empty plans text: %q", last.Text)
	}
	if len(last.Buttons) < 2 {
		t.Fatalf("empty plans buttons: %+v", last.Buttons)
	}
}

// Jury: price change between confirm and buy creates no order at new price.
func TestPriceChangeForcesReconfirm(t *testing.T) {
	b, tg, plan := fixture(t)
	ctx := context.Background()
	_ = b.HandleCallback(ctx, "c1", 42, 10, i18n.FA, b.Sign(42, "plan", plan.ID))
	var buyData string
	for _, row := range tg.Edited[len(tg.Edited)-1].Buttons {
		for _, btn := range row {
			if strings.Contains(btn.Text, "پرداخت") {
				buyData = btn.CallbackData
			}
		}
	}
	plan.PriceMinor = 20000
	b.Store.PutPlan(plan)
	if err := b.HandleCallback(ctx, "c2", 42, 10, i18n.FA, buyData); err != nil {
		t.Fatal(err)
	}
	if len(b.Store.Orders("inst-a")) != 0 {
		t.Fatal("order created at changed price without reconfirm")
	}
	if !strings.Contains(tg.Edited[len(tg.Edited)-1].Text, "200") {
		t.Fatalf("reconfirm must show new amount: %q", tg.Edited[len(tg.Edited)-1].Text)
	}
}
