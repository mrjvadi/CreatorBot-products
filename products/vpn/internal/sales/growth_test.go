package sales_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func (r *rig) set(values map[string]string) {
	r.t.Helper()
	if err := r.st.SetSettings(context.Background(), values); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) trialOn(perUser string) {
	r.set(map[string]string{settings.KeyTrialOn: "1", settings.KeyTrialMB: "500", settings.KeyTrialHours: "6", settings.KeyTrialPerUser: perUser})
}

func (r *rig) customOn() {
	r.set(map[string]string{settings.KeyCustomOn: "1", settings.KeyCustomGBPrice: "100", settings.KeyCustomDayPrice: "10",
		settings.KeyCustomGBMax: "50", settings.KeyCustomDaysMax: "60"})
}

func (r *rig) fail(err error) {
	for _, p := range r.panels {
		p.Fail(err)
	}
}

func (r *rig) services(user int64) []store.Service {
	r.t.Helper()
	list, err := r.st.Services(context.Background(), store.ServiceFilter{User: user})
	if err != nil {
		r.t.Fatal(err)
	}
	return list
}

func TestAnOrderThatCostsNothingIsFulfilledWithoutAPaymentMethod(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	if _, err := r.st.SaveDiscount(ctx, store.Discount{Code: "FREE", Percent: 100, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	o, err := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "k")
	if err != nil {
		t.Fatal(err)
	}
	o, err = r.s.ApplyCode(ctx, o.ID, 7, "free")
	if err != nil || o.Amount != 0 {
		t.Fatal(o, err)
	}
	if offer, err := r.s.Offer(ctx, o); err != nil || len(offer.Ways) != 1 || !offer.Has(payments.KindWallet) {
		t.Fatal("a free order asks for more than a confirmation", offer, err)
	}
	out, err := r.s.PayWithWallet(ctx, o.ID, 7)
	if err != nil || out.Service.ID == 0 || r.balance(7) != 0 || r.accounts() != 1 {
		t.Fatal(out, err)
	}
}

func TestConcurrentTapsGiveNoMoreTrialsThanAllowed(t *testing.T) {
	r := newRig(t, 2)
	r.trialOn("1")
	var wg sync.WaitGroup
	var mu sync.Mutex
	given := 0
	for range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.s.GiveTrial(context.Background(), 7)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				given++
			case !errors.Is(err, store.ErrTrialUsed):
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	list := r.services(7)
	if given != 1 || len(list) != 1 || r.accounts() != 1 {
		t.Fatal(given, len(list), r.accounts())
	}
	v := list[0]
	if !v.Trial || v.PriceMinor != 0 || v.VolumeBytes != 500<<20 || !v.ExpiresAt.Equal(r.now.Add(6*time.Hour)) {
		t.Fatal(v)
	}
}

func TestATrialIsGivenBackWhenThePanelFails(t *testing.T) {
	r := newRig(t, 1)
	r.trialOn("1")
	r.fail(panel.ErrUnavailable)
	if _, err := r.s.GiveTrial(context.Background(), 7); !errors.Is(err, sales.ErrTrialFailed) {
		t.Fatal(err)
	}
	r.fail(nil)
	if _, err := r.s.GiveTrial(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.GiveTrial(context.Background(), 7); !errors.Is(err, store.ErrTrialUsed) {
		t.Fatal(err)
	}
}

func TestATrialCannotBeRenewedExtendedOrMovedAndIsNotOfferedWhenOff(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	if _, err := r.s.GiveTrial(ctx, 7); !errors.Is(err, sales.ErrTrialOff) {
		t.Fatal(err)
	}
	r.trialOn("1")
	r.set(map[string]string{settings.KeyExtraGBPrice: "5", settings.KeyExtraDayPrice: "5"})
	out, err := r.s.GiveTrial(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	id := out.Service.ID
	_, e1 := r.s.StartRenew(ctx, 7, id, "a")
	_, e2 := r.s.StartExtraVolume(ctx, 7, id, 1, "b")
	_, e3 := r.s.StartExtraDays(ctx, 7, id, 1, "c")
	_, e4 := r.s.StartMove(ctx, 7, id, r.loc.ID+1, "d")
	for _, e := range []error{e1, e2, e3, e4} {
		if !errors.Is(e, sales.ErrNotSold) {
			t.Fatal(e1, e2, e3, e4)
		}
	}
}

func TestAComposedPlanIsPricedByTheSettingsAloneAndCanBeRenewed(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	if _, err := r.s.StartCustom(ctx, 7, r.loc.ID, 10, 10, "off"); !errors.Is(err, sales.ErrNotSold) {
		t.Fatal(err)
	}
	r.customOn()
	for _, c := range [][2]int{{0, 10}, {51, 10}, {10, 61}, {-5, 10}, {10, 0}} {
		if _, err := r.s.StartCustom(ctx, 7, r.loc.ID, c[0], c[1], "bad"); !errors.Is(err, sales.ErrAmount) {
			t.Fatal(c, err)
		}
	}
	o, err := r.s.StartCustom(ctx, 7, r.loc.ID, 20, 30, "k")
	if err != nil || o.Amount != 2300 {
		t.Fatal(o, err)
	}
	r.fund(7, 10000)
	out, err := r.s.PayWithWallet(ctx, o.ID, 7)
	if err != nil || out.Service.CustomGB != 20 || out.Service.VolumeBytes != 20<<30 || !out.Service.ExpiresAt.Equal(r.now.AddDate(0, 0, 30)) {
		t.Fatal(out.Service, err)
	}
	r.set(map[string]string{settings.KeyCustomGBPrice: "200"})
	renew, err := r.s.StartRenew(ctx, 7, out.Service.ID, "r")
	if err != nil || renew.Amount != 4300 {
		t.Fatal(renew, err)
	}
	again, err := r.s.PayWithWallet(ctx, renew.ID, 7)
	if err != nil || !again.Service.ExpiresAt.Equal(r.now.AddDate(0, 0, 60)) || r.balance(7) != 10000-2300-4300 {
		t.Fatal(again.Service.ExpiresAt, err, r.balance(7))
	}
}

func TestTheInviterIsPaidOncePerBuyOfWhatWasReallyPaid(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	r.set(map[string]string{settings.KeyReferralOn: "1", settings.KeyReferralPercent: "10"})
	if _, _, err := r.st.EnsureInvitedUser(ctx, 9, "new", 8); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.SaveDiscount(ctx, store.Discount{Code: "HALF", Percent: 50, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	r.fund(9, 5000)
	o, _ := r.s.StartBuy(ctx, 9, r.prod.ID, r.loc.ID, "k")
	o, err := r.s.ApplyCode(ctx, o.ID, 9, "half")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.PayWithWallet(ctx, o.ID, 9); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 5 { // the fulfilment replayed
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = r.s.Complete(ctx, o.ID) }()
	}
	wg.Wait()
	if r.balance(8) != 50 {
		t.Fatal("reward of 10% of 500, got", r.balance(8))
	}
	// a top-up, a trial and a customer nobody invited give nothing
	r.trialOn("1")
	if _, err := r.s.GiveTrial(ctx, 9); err != nil {
		t.Fatal(err)
	}
	if _, err := r.buy(8, "own"); !errors.Is(err, store.ErrInsufficient) {
		t.Fatal(err)
	}
	r.fund(7, 1000)
	if _, err := r.buy(7, "other"); err != nil || r.balance(8) != 50 {
		t.Fatal(err, r.balance(8))
	}
}

func TestAFailedPurchaseGivesNoRewardAndGivesTheCodeBack(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	r.set(map[string]string{settings.KeyReferralOn: "1", settings.KeyReferralPercent: "10"})
	_, _, _ = r.st.EnsureInvitedUser(ctx, 9, "new", 8)
	_, _ = r.st.SaveDiscount(ctx, store.Discount{Code: "HALF", Percent: 50, Enabled: true})
	r.fund(9, 1000)
	o, _ := r.s.StartBuy(ctx, 9, r.prod.ID, r.loc.ID, "k")
	o, _ = r.s.ApplyCode(ctx, o.ID, 9, "HALF")
	r.fail(panel.ErrRejected)
	if _, err := r.s.PayWithWallet(ctx, o.ID, 9); !errors.Is(err, sales.ErrRefunded) {
		t.Fatal(err)
	}
	list, _ := r.st.Discounts(ctx)
	if r.balance(9) != 1000 || r.balance(8) != 0 || list[0].Used != 0 {
		t.Fatal(r.balance(9), r.balance(8), list[0].Used)
	}
}

func TestAPaymentForAClosedOrderGoesToTheWalletAndSaysSo(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	r.set(map[string]string{settings.KeyCardNumber: "6037000000000000"})
	o, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "k")
	p, _, err := r.s.OpenCard(ctx, o.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.st.CancelOrder(ctx, o.ID, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.SubmitReceipt(ctx, p.ID, 7, "f", "u", "photo"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.s.Approve(ctx, p.ID, 1); err != nil {
		t.Fatal(err)
	}
	if r.balance(7) != 1000 || r.accounts() != 0 || len(r.rec.users[7]) != 1 {
		t.Fatal(r.balance(7), r.accounts(), r.rec.users[7])
	}
}

// An order that held a code is closed after DiscountHold, but its card payment
// stays open: money sent late is still claimed with a receipt and, once
// approved, is in the wallet, and the customer is told why.
func TestMoneySentAfterTheCodeHoldLapsedIsNotLost(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	r.set(map[string]string{settings.KeyCardNumber: "6037000000000000"})
	if _, err := r.st.SaveDiscount(ctx, store.Discount{Code: "HALF", Percent: 50, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	o, err := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "late")
	if err != nil {
		t.Fatal(err)
	}
	if o, err = r.s.ApplyCode(ctx, o.ID, 7, "half"); err != nil {
		t.Fatal(err)
	}
	p, _, err := r.s.OpenCard(ctx, o.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.st.ExpireDiscountOrders(ctx, 0); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := r.s.SubmitReceipt(ctx, p.ID, 7, "slip", "slip-u", "photo"); err != nil {
		t.Fatalf("a late receipt was refused: %v", err)
	}
	if _, changed, err := r.s.Approve(ctx, p.ID, 1); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if got := r.balance(7); got != o.Amount {
		t.Fatalf("wallet %d, paid %d", got, o.Amount)
	}
	if len(r.services(7)) != 0 {
		t.Fatal("a closed order was delivered")
	}
}
