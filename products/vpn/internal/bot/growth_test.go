package bot_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func (r *rig) set(values map[string]string) {
	r.t.Helper()
	if err := r.st.SetSettings(context.Background(), values); err != nil {
		r.t.Fatal(err)
	}
}

func TestTheTrialButtonGivesOneTestWithoutRenewButtons(t *testing.T) {
	r := newRig(t)
	r.say(cust, "/start")
	if strings.Contains(strings.Join(buttons(r.tg.last(cust)), " "), "tr") {
		t.Fatal("offered while off")
	}
	r.set(map[string]string{settings.KeyTrialOn: "1", settings.KeyTrialMB: "100", settings.KeyTrialHours: "2"})
	r.say(cust, "/start")
	r.press(cust, find(t, r.tg.last(cust), "tr"))
	if r.accounts() != 1 {
		t.Fatal(r.accounts())
	}
	r.press(cust, "tr")
	if r.accounts() != 1 || !strings.Contains(r.tg.text(cust), "قبلاً") {
		t.Fatal(r.tg.text(cust))
	}
	r.say(cust, "/start")
	r.press(cust, "m:v:1")
	for _, d := range buttons(r.tg.last(cust)) {
		if strings.HasPrefix(d, "m:r:") || strings.HasPrefix(d, "m:g:") {
			t.Fatal("a trial offers", d)
		}
	}
	r.press(cust, "m:r:1") // a forged button
	if !strings.Contains(r.tg.text(cust), "فروخته نمی‌شود") {
		t.Fatal(r.tg.text(cust))
	}
}

func TestAnInvitationLinkCountsOnlyNewCustomers(t *testing.T) {
	r := newRig(t)
	r.set(map[string]string{settings.KeyReferralOn: "1", settings.KeyReferralPercent: "10"})
	r.say(cust, "/start")
	r.say(other, fmt.Sprintf("/start ref_%d", cust))
	r.say(cust, "/start ref_8") // an existing customer gets no inviter
	r.press(cust, find(t, r.tg.last(cust), "rf"))
	got := r.tg.text(cust)
	if !strings.Contains(got, fmt.Sprintf("https://t.me/my_vpn_bot?start=ref_%d", cust)) || !strings.Contains(got, "دعوت‌شده‌ها: 1") {
		t.Fatal(got)
	}
	if n, _ := r.st.ReferralCount(context.Background(), other); n != 0 {
		t.Fatal(n)
	}
}

func TestAComposedPlanIsAskedAndCodesAreTypedButPricesNeverComeFromTheButton(t *testing.T) {
	r := newRig(t)
	r.set(map[string]string{settings.KeyCustomOn: "1", settings.KeyCustomGBPrice: "100", settings.KeyCustomDayPrice: "10",
		settings.KeyCustomGBMax: "50"})
	if _, err := r.st.SaveDiscount(context.Background(), store.Discount{Code: "HALF", Percent: 50, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "cu:"))
	r.say(cust, "۵۰۰")
	if !strings.Contains(r.tg.text(cust), "بیرون از محدوده") {
		t.Fatal("out of bounds accepted", r.tg.text(cust))
	}
	r.say(cust, "۲۰")
	r.say(cust, "۳۰")
	if !strings.Contains(r.tg.text(cust), "2,300") {
		t.Fatal(r.tg.text(cust))
	}
	r.press(cust, find(t, r.tg.last(cust), "y:k:"))
	r.say(cust, "nothing")
	if !strings.Contains(r.tg.text(cust), "وجود ندارد") {
		t.Fatal(r.tg.text(cust))
	}
	r.say(cust, "half")
	o, err := r.st.Orders(context.Background(), store.OrderFilter{User: cust, Status: store.OrderPending})
	if err != nil || len(o) != 1 || o[0].Amount != 1150 || o[0].Discount != 1150 {
		t.Fatal(o, err)
	}
	// forged data: an unknown location, another product id, a foreign order
	r.press(cust, "cu:999")
	r.say(cust, "5")
	r.say(cust, "5")
	if !strings.Contains(r.tg.text(cust), "جا ندارد") {
		t.Fatal(r.tg.text(cust))
	}
	r.say(other, "/start")
	r.press(other, fmt.Sprintf("y:k:%d", o[0].ID))
	if !strings.Contains(r.tg.text(other), "دیگر وجود ندارد") {
		t.Fatal(r.tg.text(other))
	}
}
