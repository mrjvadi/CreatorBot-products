package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

func growthStore(t *testing.T) *store.Store {
	t.Helper()
	s := payStore(t, "inst_A")
	on := map[string]string{store.SettingDiscountsOn: "1", referral.KeyOn: "1", referral.KeyPercent: "10"}
	if err := s.SetSettings(context.Background(), on); err != nil {
		t.Fatal(err)
	}
	return s
}

func mkCode(t *testing.T, s *store.Store, d discount.Discount) discount.Discount {
	t.Helper()
	d.Enabled = true
	out, err := s.SaveDiscount(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func planSubject(p pay.Plan, codeID int) pay.Subject {
	return pay.Subject{Kind: pay.KindPlan, PlanID: p.ID, Title: p.Title, Currency: p.Currency, Amount: p.PriceMinor, DiscountID: codeID}
}

func used(t *testing.T, s *store.Store) int {
	t.Helper()
	list, err := s.Discounts(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("codes: %v %v", list, err)
	}
	return list[0].Used
}

func TestADiscountedPaymentChargesWhatItShows(t *testing.T) {
	s := growthStore(t)
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	d := mkCode(t, s, discount.Discount{Code: "OFF20", Percent: 20, PerUser: 1})
	p, err := storetest.CreateDiscountedPayment(ctx, s, 7, planSubject(plan, d.ID), pay.Card, "abc", at)
	if err != nil {
		t.Fatal(err)
	}
	if p.AmountMinor != 40000 || p.Discount != 10000 || p.DiscountCode != "OFF20" || used(t, s) != 1 {
		t.Fatalf("payment %+v, used %d", p, used(t, s))
	}
}

func TestAPaymentThatEndsUnpaidGivesTheUseBack(t *testing.T) {
	s := growthStore(t)
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	d := mkCode(t, s, discount.Discount{Code: "ONE", Percent: 50, MaxUses: 1, PerUser: 1})
	p, err := storetest.CreateDiscountedPayment(ctx, s, 7, planSubject(plan, d.ID), pay.Card, "abc", at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.CreateDiscountedPayment(ctx, s, 8, planSubject(plan, d.ID), pay.Card, "def", at); !errors.Is(err, discount.ErrUsedUp) {
		t.Fatalf("the only use is held: %v", err)
	}
	if _, changed, err := storetest.FailPayment(ctx, s, p.ID, at); err != nil || !changed {
		t.Fatalf("fail: %v %v", changed, err)
	}
	if got := used(t, s); got != 0 {
		t.Fatalf("used = %d after the payment failed", got)
	}
}

func TestRacingWalletPurchasesTakeTheLastUseOnce(t *testing.T) {
	s := growthStore(t)
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	d := mkCode(t, s, discount.Discount{Code: "LAST", Percent: 10, MaxUses: 1})
	const buyers = 12
	for u := int64(1); u <= buyers; u++ {
		fund(t, s, u, 50000)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for u := int64(1); u <= buyers; u++ {
		wg.Add(1)
		go func(u int64) {
			defer wg.Done()
			_, err := s.PayWithWallet(ctx, store.WalletPurchase{User: u, Kind: pay.KindPlan, PlanID: plan.ID, DiscountID: d.ID}, at)
			switch {
			case err == nil:
				mu.Lock()
				won++
				mu.Unlock()
			case !errors.Is(err, discount.ErrUsedUp):
				t.Errorf("buyer %d: %v", u, err)
			}
		}(u)
	}
	wg.Wait()
	if won != 1 || used(t, s) != 1 {
		t.Fatalf("won %d, used %d", won, used(t, s))
	}
}

func TestAFullDiscountNeedsNoMoney(t *testing.T) {
	s := growthStore(t)
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	d := mkCode(t, s, discount.Discount{Code: "FREE", Percent: 100, PerUser: 1})
	r, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindPlan, PlanID: plan.ID, DiscountID: d.ID}, at)
	if err != nil || r.Amount != 0 || r.LedgerID != 0 {
		t.Fatalf("receipt %+v %v", r, err)
	}
	subs, err := s.Subscribers(ctx, true, at, 10)
	if err != nil || len(subs) != 1 {
		t.Fatalf("subscribers %v %v", subs, err)
	}
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindPlan, PlanID: plan.ID, DiscountID: d.ID}, at); !errors.Is(err, discount.ErrPerUser) {
		t.Fatalf("a second use by the same buyer: %v", err)
	}
}

func TestSwitchedOffNoNewUseIsTakenAndAHeldOneStays(t *testing.T) {
	s := growthStore(t)
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	d := mkCode(t, s, discount.Discount{Code: "KEEP", Percent: 20})
	p, err := storetest.CreateDiscountedPayment(ctx, s, 7, planSubject(plan, d.ID), pay.Card, "abc", at)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetSettings(ctx, map[string]string{store.SettingDiscountsOn: "0"}); err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.CreateDiscountedPayment(ctx, s, 8, planSubject(plan, d.ID), pay.Card, "def", at); !discount.IsRefusal(err) {
		t.Fatalf("switched off: %v", err)
	}
	if ok, err := s.HasLiveDiscount(ctx, at); err != nil || ok {
		t.Fatalf("switched off, still offered: %v %v", ok, err)
	}
	if _, err := storetest.SubmitReference(ctx, s, p.ID, 7, "R1"); err != nil {
		t.Fatal(err)
	}
	got, _, err := storetest.ConfirmPayment(ctx, s, p.ID, 1001, "", at)
	if err != nil || got.AmountMinor != 40000 || used(t, s) != 1 {
		t.Fatalf("held discount: %+v %v", got, err)
	}
}

func TestTheInviterIsRewardedOnceAndARefundTakesItBack(t *testing.T) {
	s := growthStore(t)
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	if err := s.TouchInvitedUser(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AdjustWallet(ctx, 1, pay.IRT, 1, 99, "seed"); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchInvitedUser(ctx, 7, 1); err != nil {
		t.Fatal(err)
	}
	p, err := storetest.CreatePayment(ctx, s, 7, plan.ID, pay.Card, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.SubmitReference(ctx, s, p.ID, 7, "R1"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, err := storetest.ConfirmPayment(ctx, s, p.ID, 1001, "", at); err != nil && !errors.Is(err, store.ErrNotPending) {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := balance(t, s, 1); got != 5001 {
		t.Fatalf("inviter has %d, want the seed and 10%% once", got)
	}
	if _, _, err := s.RefundPayment(ctx, p.ID, 1001, at); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, 1); got != 1 {
		t.Fatalf("after the refund the inviter has %d", got)
	}
}

func TestAWalletTopUpRewardsNobody(t *testing.T) {
	s := growthStore(t)
	ctx := context.Background()
	if err := s.TouchInvitedUser(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.TouchInvitedUser(ctx, 7, 1); err != nil {
		t.Fatal(err)
	}
	p, err := storetest.CreateSubjectPayment(ctx, s, 7, pay.Subject{Kind: pay.KindTopup, Title: "topup", Currency: pay.IRT, Amount: 1000}, pay.Card, "t1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.SubmitReference(ctx, s, p.ID, 7, "R2"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := storetest.ConfirmPayment(ctx, s, p.ID, 1001, "", at); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, 1); got != 0 {
		t.Fatalf("a top-up paid a reward of %d", got)
	}
}
