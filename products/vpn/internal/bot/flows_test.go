package bot_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestStartShowsTheHomeAndABlockedUserGetsNothing(t *testing.T) {
	r := newRig(t)
	r.say(cust, "/start")
	m := r.tg.last(cust)
	if !strings.Contains(m.text, "👋") {
		t.Fatal(m.text)
	}
	for _, want := range []string{"b:l", "m:l:0", "w:h"} {
		find(t, m, want)
	}
	if err := r.st.SetBlocked(context.Background(), cust, true); err != nil {
		t.Fatal(err)
	}
	before := len(r.tg.to(cust))
	r.say(cust, "/start")
	r.press(cust, "b:l")
	if len(r.tg.to(cust)) != before {
		t.Fatal("a blocked user was answered")
	}
}

func TestBuyingFromTheWalletEndToEndDeliversTheLinkAsAQRCode(t *testing.T) {
	r := newRig(t)
	r.fund(cust, 1500)
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	if !strings.Contains(r.tg.text(cust), "بسته") {
		t.Fatal(r.tg.text(cust))
	}
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	if !strings.Contains(r.tg.text(cust), "1,000") {
		t.Fatalf("the price is not shown: %q", r.tg.text(cust))
	}
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	var photo *shown
	for _, m := range r.tg.to(cust) {
		if m.kind == "photo" {
			photo = m
		}
	}
	if photo == nil || !strings.Contains(photo.text, "https://fake.example/sub/vpn_000001") {
		t.Fatalf("no QR with the link: %+v", r.tg.to(cust))
	}
	if r.accounts() != 1 {
		t.Fatalf("accounts = %d", r.accounts())
	}
	if b, _ := r.st.WalletBalance(context.Background(), cust, "IRT"); b != 500 {
		t.Fatalf("balance %d", b)
	}
	// pressing the pay button again (an old message) does not charge twice
	r.pressOn(cust, 101, "y:w:1")
	if b, _ := r.st.WalletBalance(context.Background(), cust, "IRT"); b != 500 || r.accounts() != 1 {
		t.Fatalf("double charge: balance %d accounts %d", b, r.accounts())
	}
}

// V1 through the bot: a dead panel's location is not on the list.
func TestADeadPanelsLocationIsNotOffered(t *testing.T) {
	r := newRig(t)
	_ = r.st.SetHealth(context.Background(), r.pid, store.HealthResult{ErrClass: "unavailable", FailStreak: 1, At: r.now, NextAt: r.now})
	r.say(cust, "/start")
	r.press(cust, "b:l")
	if got := r.tg.text(cust); !strings.Contains(got, "فعلاً") || len(buttons(r.tg.last(cust))) != 1 {
		t.Fatalf("%q %v", got, buttons(r.tg.last(cust)))
	}
}

// V3 through the bot: the panel fails after payment, the customer is told and refunded.
func TestAPanelFailureAfterPaymentTellsTheCustomerAndRefunds(t *testing.T) {
	r := newRig(t)
	r.fund(cust, 1000)
	r.panels[r.pid].Fail(panel.ErrUnavailable)
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	if b, _ := r.st.WalletBalance(context.Background(), cust, "IRT"); b != 1000 || r.accounts() != 0 {
		t.Fatalf("balance %d accounts %d", b, r.accounts())
	}
	said := ""
	for _, m := range r.tg.to(cust) {
		said += m.text + "\n"
	}
	if !strings.Contains(said, "برگشت") {
		t.Fatalf("the customer was not told: %s", said)
	}
	if got := r.tg.text(owner); !strings.Contains(got, "unavailable") {
		t.Fatalf("the admin was not told: %q", got)
	}
}

func TestACardPaymentWithAReceiptPhoneEditsEveryMessageOnApproval(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	_ = r.st.SetSetting(ctx, "card_number", "6037997712345678")
	_ = r.st.SetSetting(ctx, "card_holder", "علی")
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	if len(find2(r.tg.last(cust), "y:w:")) != 0 {
		t.Fatal("the wallet is offered with an empty balance")
	}
	r.press(cust, find(t, r.tg.last(cust), "y:c:"))
	if !strings.Contains(r.tg.text(cust), "6037997712345678") {
		t.Fatalf("no card number: %q", r.tg.text(cust))
	}
	r.photo(cust, "RCPT", "UNIQ")
	waiting := r.tg.last(cust)
	if !strings.Contains(waiting.text, "رسید") {
		t.Fatal(waiting.text)
	}
	adminMsg := r.tg.last(owner)
	if adminMsg.kind != "file:RCPT" {
		t.Fatalf("the admin got %+v", adminMsg)
	}
	approve, reject := find(t, adminMsg, "pa:a:"), find(t, adminMsg, "pa:r:")

	// a stranger cannot decide
	r.press(other, approve)
	if r.accounts() != 0 {
		t.Fatal("a non-admin approved")
	}
	// the same picture on another payment is refused with a clear line
	r.say(other, "/start")
	r.press(other, "b:l")
	r.press(other, find(t, r.tg.last(other), "b:p:"))
	r.press(other, find(t, r.tg.last(other), "b:c:"))
	r.press(other, find(t, r.tg.last(other), "y:c:"))
	r.photo(other, "RCPT2", "UNIQ")
	if !strings.Contains(r.tg.text(other), "قبلاً استفاده") {
		t.Fatalf("duplicate receipt: %q", r.tg.text(other))
	}

	r.pressOn(owner, adminMsg.id, approve)
	r.pressOn(owner, adminMsg.id, approve) // pressed twice
	r.pressOn(owner, adminMsg.id, reject)  // too late to change its mind
	if r.accounts() != 1 {
		t.Fatalf("accounts = %d", r.accounts())
	}
	// the payer's waiting message and the admin's notice both show the decision
	for _, m := range r.tg.to(cust) {
		if m.id == waiting.id && !strings.Contains(m.text, "تأیید شد") {
			t.Fatalf("payer message: %q", m.text)
		}
	}
	for _, m := range r.tg.to(owner) {
		if m.id == adminMsg.id && (!strings.Contains(m.text, "تأیید شد") || len(buttons(m)) != 0) {
			t.Fatalf("admin message: %q %v", m.text, buttons(m))
		}
	}
	photos := 0
	for _, m := range r.tg.to(cust) {
		if m.kind == "photo" {
			photos++
		}
	}
	if photos != 1 {
		t.Fatalf("delivered %d times", photos)
	}
}

func find2(m *shown, prefix string) []string {
	var out []string
	for _, d := range buttons(m) {
		if strings.HasPrefix(d, prefix) {
			out = append(out, d)
		}
	}
	return out
}

func TestARejectedReceiptTellsThePayerAndServesNothing(t *testing.T) {
	r := newRig(t)
	_ = r.st.SetSetting(context.Background(), "card_number", "6037")
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:c:"))
	r.photo(cust, "R", "U")
	waiting := r.tg.last(cust)
	adm := r.tg.last(owner)
	r.pressOn(owner, adm.id, find(t, adm, "pa:r:"))
	for _, m := range r.tg.to(cust) {
		if m.id == waiting.id && !strings.Contains(m.text, "رد شد") {
			t.Fatalf("payer message: %q", m.text)
		}
	}
	if r.accounts() != 0 {
		t.Fatal("served after a rejection")
	}
}

func TestAReceiptWithNoOpenPaymentSaysWhatToDo(t *testing.T) {
	r := newRig(t)
	r.photo(cust, "R", "U")
	if !strings.Contains(r.tg.text(cust), "کارت‌به‌کارت") || len(r.tg.to(owner)) != 0 {
		t.Fatalf("%q", r.tg.text(cust))
	}
}

func TestStarsPaymentSendsAnInvoiceForTheRightAmount(t *testing.T) {
	r := newRig(t)
	_ = r.st.SetSetting(context.Background(), "stars_rate", "300")
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:s:"))
	if len(r.tg.invoices) != 1 || r.tg.invoices[0] != fmt.Sprintf("%d:pay:1:4", cust) {
		t.Fatalf("invoices = %v", r.tg.invoices)
	}
}

func TestMyServicesShowDetailsLinksAndRenewal(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.fund(cust, 5000)
	buy := func() {
		r.say(cust, "/start")
		r.press(cust, "b:l")
		r.press(cust, find(t, r.tg.last(cust), "b:p:"))
		r.press(cust, find(t, r.tg.last(cust), "b:c:"))
		r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	}
	buy()
	r.say(cust, "/services")
	list := r.tg.last(cust)
	r.press(cust, find(t, list, "m:v:"))
	card := r.tg.text(cust)
	for _, want := range []string{"ماهانه", "فعال", "vpn_000001", "30 روز"} {
		if !strings.Contains(card, want) {
			t.Fatalf("%q missing from %q", want, card)
		}
	}
	// links again
	photosBefore := countKind(r, "photo")
	r.press(cust, find(t, r.tg.last(cust), "m:k:"))
	if countKind(r, "photo") != photosBefore+1 {
		t.Fatal("no QR the second time")
	}
	// renew: time passes, then the wallet pays
	r.now = r.now.AddDate(0, 0, 10)
	r.say(cust, "/services")
	r.press(cust, find(t, r.tg.last(cust), "m:v:"))
	r.press(cust, find(t, r.tg.last(cust), "m:r:"))
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	svcs, _ := r.st.Services(ctx, store.ServiceFilter{User: cust})
	if len(svcs) != 1 || svcs[0].ExpiresAt == nil || !svcs[0].ExpiresAt.Equal(r.now.AddDate(0, 0, 50)) {
		t.Fatalf("renewal: %+v", svcs)
	}
	// another customer cannot open it
	r.say(other, "/start")
	r.pressOn(other, r.tg.last(other).id, "m:v:1")
	if !strings.Contains(r.tg.text(other), "دیگر وجود ندارد") {
		t.Fatalf("%q", r.tg.text(other))
	}
}

func TestAReminderCarriesARenewButtonThatOpensTheRenewFlow(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	r.fund(cust, 5000)
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	svcs, _ := r.st.Services(ctx, store.ServiceFilter{User: cust})
	r.note.Tell(ctx, cust, botcopy.Note{Key: "remind.expiry", Renew: svcs[0].ID, Values: botcopy.ServiceValues(context.Background(), svcs[0], r.now)})
	reminder := r.tg.last(cust)
	if !strings.Contains(reminder.text, "رو به پایان است") {
		t.Fatalf("%q", reminder.text)
	}
	r.pressOn(cust, reminder.id, find(t, reminder, "m:r:"))
	if !strings.Contains(r.tg.text(cust), "تمدید") {
		t.Fatalf("the button did not open the renew flow: %q", r.tg.text(cust))
	}
}

func countKind(r *rig, kind string) int {
	n := 0
	for _, m := range r.tg.to(cust) {
		if m.kind == kind {
			n++
		}
	}
	return n
}

func TestTheWalletShowsBalanceTopsUpAndListsTheLastRows(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	_ = r.st.SetSetting(ctx, "card_number", "6037")
	r.fund(cust, 2500)
	r.say(cust, "/wallet")
	if !strings.Contains(r.tg.text(cust), "2,500") {
		t.Fatalf("balance: %q", r.tg.text(cust))
	}
	r.press(cust, "w:t")
	r.say(cust, "abc")
	if !strings.Contains(r.tg.text(cust), "فقط با عدد") {
		t.Fatalf("%q", r.tg.text(cust))
	}
	r.say(cust, "۱۰۰٬۰۰۰")
	if len(find2(r.tg.last(cust), "y:c:")) != 1 || len(find2(r.tg.last(cust), "y:w:")) != 0 {
		t.Fatalf("a top-up is paid by card, never by the wallet: %v", buttons(r.tg.last(cust)))
	}
	r.press(cust, "w:l")
	if !strings.Contains(r.tg.text(cust), "اصلاح مدیر") {
		t.Fatalf("ledger: %q", r.tg.text(cust))
	}
}

func TestMoveAndExtrasAreOfferedFromTheServiceCard(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	_ = r.st.SetSetting(ctx, "extra_gb_price", "100")
	r.fund(cust, 3000)
	r.say(cust, "/start")
	r.press(cust, "b:l")
	r.press(cust, find(t, r.tg.last(cust), "b:p:"))
	r.press(cust, find(t, r.tg.last(cust), "b:c:"))
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	r.say(cust, "/services")
	r.press(cust, find(t, r.tg.last(cust), "m:v:"))
	r.press(cust, find(t, r.tg.last(cust), "m:g:"))
	r.press(cust, find(t, r.tg.last(cust), "m:G:"))
	r.press(cust, find(t, r.tg.last(cust), "y:w:"))
	svcs, _ := r.st.Services(ctx, store.ServiceFilter{User: cust})
	if len(svcs) != 1 || svcs[0].VolumeBytes != 15<<30 {
		t.Fatalf("extra volume: %+v", svcs)
	}
}
