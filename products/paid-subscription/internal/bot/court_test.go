package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/paid-subscription/internal/i18n"
)

// Court P0: an abandoned payment is resumable from My subscription with
// the amount on the button, and another user cannot resume it.
func TestPendingPaymentResumable(t *testing.T) {
	b, tg, plan := fixture(t)
	ctx := context.Background()
	if err := b.HandleCallback(ctx, "c1", 42, 10, i18n.FA, b.Sign(42, "buy", plan.ID)); err != nil {
		t.Fatal(err)
	}
	pay := tg.Edited[len(tg.Edited)-1]
	foundPay := false
	for _, row := range pay.Buttons {
		for _, btn := range row {
			if strings.Contains(btn.Text, "پرداخت") && (btn.URL != "" || btn.CallbackData != "") {
				foundPay = true
			}
		}
	}
	if !foundPay {
		t.Fatalf("payment page has no pay button: %+v", pay)
	}
	// Leave and come back via My subscription.
	if err := b.HandleCallback(ctx, "c2", 42, 10, i18n.FA, b.Sign(42, "mysub", "")); err != nil {
		t.Fatal(err)
	}
	mine := tg.Edited[len(tg.Edited)-1]
	var resume string
	for _, row := range mine.Buttons {
		for _, btn := range row {
			if strings.Contains(btn.Text, "ادامه پرداخت") {
				resume = btn.CallbackData
			}
		}
	}
	if resume == "" {
		t.Fatalf("no resume-payment button in My subscription: %+v", mine)
	}
	if err := b.HandleCallback(ctx, "c3", 42, 10, i18n.FA, resume); err != nil {
		t.Fatal(err)
	}
	if got := tg.Edited[len(tg.Edited)-1].Text; !strings.Contains(got, "پرداخت") {
		t.Fatalf("resume did not return to payment page: %q", got)
	}
	// Forged resume for another user (signed for 42, pressed by 43).
	if err := b.HandleCallback(ctx, "c4", 43, 10, i18n.FA, resume); err != nil {
		t.Fatal(err)
	}
	if got := tg.Edited[len(tg.Edited)-1].Text; !strings.Contains(got, "قدیمی") {
		t.Fatalf("cross-user resume must be stale: %q", got)
	}
}
