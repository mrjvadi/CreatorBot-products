package bot_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// A buyer types a code on the plan screen; the card instructions ask for the
// discounted amount and the payment holds one use.
func TestACodeTypedOnThePlanScreenIsChargedByCard(t *testing.T) {
	r := paidRig(t, true)
	ctx := context.Background()
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	if err := r.st.SetSettings(ctx, map[string]string{store.SettingDiscountsOn: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.SaveDiscount(ctx, discount.Discount{Code: "OFF20", Percent: 20, PerUser: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()

	r.say(user, "vip")
	r.press(user, button(r.tg.last(), "pay:p:"))
	ask := button(r.tg.last(), "by:p:")
	if !strings.HasSuffix(ask, "|k") {
		t.Fatalf("no code button: %q", kbText(r.tg.last()))
	}
	r.press(user, ask)
	r.say(user, "off20")
	card := ""
	if m := r.tg.last(); m.kb != nil {
		for _, row := range m.kb.InlineKeyboard {
			for _, b := range row {
				if strings.HasSuffix(b.CallbackData, "|m:card|d") {
					card = b.CallbackData
				}
			}
		}
	}
	if card == "" {
		t.Fatalf("no discounted card button: %q / %q", r.tg.last().text, kbText(r.tg.last()))
	}
	r.press(user, card)
	if got := r.tg.last().text; !strings.Contains(got, "40,000") {
		t.Fatalf("the instructions must ask for the discounted amount: %q", got)
	}
	list, err := r.st.Discounts(ctx)
	if err != nil || len(list) != 1 || list[0].Used != 1 {
		t.Fatalf("uses: %+v %v", list, err)
	}
}

// The payment step is forgotten after some minutes and the code's time runs
// out; a receipt photo sent hours later still reaches the admins.
func TestAReceiptPhotoSentHoursLaterReachesTheAdmins(t *testing.T) {
	r := paidRig(t, true)
	ctx := context.Background()
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	if err := r.st.SetSettings(ctx, map[string]string{store.SettingDiscountsOn: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.SaveDiscount(ctx, discount.Discount{Code: "OFF20", Percent: 20, PerUser: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.say(user, "vip")
	r.press(user, button(r.tg.last(), "pay:p:"))
	r.press(user, button(r.tg.last(), "by:p:"))
	r.say(user, "off20")
	card := ""
	for _, row := range r.tg.last().kb.InlineKeyboard {
		for _, b := range row {
			if strings.HasSuffix(b.CallbackData, "|m:card|d") {
				card = b.CallbackData
			}
		}
	}
	r.press(user, card)

	*r.nowRef = time.Now().Add(3 * time.Hour)
	lastPaySvc.ExpireHeld(ctx)
	r.tg.reset()
	r.sendPhoto(user, "receipt", "receipt-u")
	// nothing is claimed until the payer says it is the receipt
	if list, _ := r.st.Payments(ctx, store.PaymentFilter{Status: pay.Pending, TelegramID: user}); len(list) != 0 {
		t.Fatalf("queued without asking: %+v", list)
	}
	r.press(user, button(r.tg.last(), "pay:ly:"))

	list, err := r.st.Payments(ctx, store.PaymentFilter{Status: pay.Pending, TelegramID: user})
	if err != nil || len(list) != 1 || !list[0].CodeLapsed || list[0].ReceiptFileID != "receipt" {
		t.Fatalf("the late receipt is not queued: %+v %v (%q)", list, err, r.tg.last().text)
	}
}

func TestAPictureThatIsNotAReceiptIsAskedAboutOnceAndNeverClaimed(t *testing.T) {
	r := paidRig(t, true)
	ctx := context.Background()
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	r.tg.reset()
	r.say(user, "vip")
	r.press(user, button(r.tg.last(), "pay:p:"))
	r.press(user, button(r.tg.last(), "pay:m:"))
	*r.nowRef = time.Now().Add(20 * time.Minute)
	r.press(user, "u:m") // the payment step is long gone

	r.tg.reset()
	r.sendPhoto(user, "cat", "cat-u")
	no := button(r.tg.last(), "pay:ln:")
	if no == "" {
		t.Fatalf("not asked: %q", r.tg.last().text)
	}
	r.press(user, no)
	r.tg.reset()
	r.sendPhoto(user, "cat2", "cat2-u")
	for _, m := range r.tg.out {
		if m.kb != nil && button(m, "pay:ly:") != "" {
			t.Fatal("asked again after a no")
		}
	}
	if list, _ := r.st.Payments(ctx, store.PaymentFilter{TelegramID: user}); len(list) != 1 || list[0].ReceiptFileID != "" {
		t.Fatalf("a claim was made: %+v", list)
	}
	// the payer who does have a receipt is not locked out
	r.press(user, "pay:lr")
	r.sendPhoto(user, "slip", "slip-u")
	r.press(user, button(r.tg.last(), "pay:ly:"))
	list, _ := r.st.Payments(ctx, store.PaymentFilter{Status: pay.Pending, TelegramID: user})
	if len(list) != 1 || list[0].ReceiptFileID != "slip" {
		t.Fatalf("the receipt did not arrive: %+v", list)
	}
}
