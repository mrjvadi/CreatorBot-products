package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

// topup opens and confirms a card top-up of n toman for a user.
func topup(t *testing.T, s *store.Store, user, n int64) store.Payment {
	t.Helper()
	p, err := storetest.CreateSubjectPayment(context.Background(), s, user, pay.Subject{Kind: pay.KindTopup, Title: "t", Currency: pay.IRT, Amount: n}, pay.Card, "")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func balance(t *testing.T, s *store.Store, user int64) int64 {
	t.Helper()
	n, err := s.WalletBalance(context.Background(), user, pay.IRT)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func sumsMatch(t *testing.T, s *store.Store, user int64) {
	t.Helper()
	bal, led, err := s.WalletTotals(context.Background(), user, pay.IRT)
	if err != nil || bal != led {
		t.Fatalf("balance %d but the ledger sums to %d (%v)", bal, led, err)
	}
}

func TestAConfirmedTopupCreditsTheWalletOnce(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	p := topup(t, s, 7, 100000)
	if p.Kind != pay.KindTopup || p.PlanTitle != "" {
		t.Fatalf("topup payment: %+v", p)
	}
	for i := 0; i < 3; i++ { // a double click, a replayed callback, a second admin
		if _, _, err := storetest.ConfirmPayment(ctx, s, p.ID, 99, "", at); err != nil {
			t.Fatal(err)
		}
	}
	if got := balance(t, s, 7); got != 100000 {
		t.Fatalf("balance = %d, want 100000 (credited once)", got)
	}
	rows, _ := s.WalletLedger(ctx, 7, "", 0, 10)
	if len(rows) != 1 || rows[0].Reason != store.ReasonTopup || rows[0].PaymentID != p.ID || rows[0].BalanceAfter != 100000 {
		t.Fatalf("ledger: %+v", rows)
	}
	sumsMatch(t, s, 7)
	// A rejected top-up credits nothing.
	q := topup(t, s, 7, 5)
	if _, _, err := storetest.RejectPayment(ctx, s, q.ID, 99, at); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, 7); got != 100000 {
		t.Fatalf("a rejected top-up moved the balance to %d", got)
	}
}

func TestSimultaneousWalletPurchasesCannotOverdraw(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan, err := s.CreatePlan(ctx, pay.Plan{Title: "P", PriceMinor: 30, Currency: pay.IRT, DurationDays: 30, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AdjustWallet(ctx, 7, pay.IRT, 100, 99, "start"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, short := 0, 0
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindPlan, PlanID: plan.ID}, at)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, store.ErrInsufficientFunds):
				short++
			default:
				t.Errorf("unexpected: %v", err)
			}
		}()
	}
	wg.Wait()
	if ok != 3 || short != 9 {
		t.Fatalf("%d purchases went through and %d were refused; 100 covers exactly three of 30", ok, short)
	}
	if got := balance(t, s, 7); got != 10 {
		t.Fatalf("balance = %d, want 10", got)
	}
	sumsMatch(t, s, 7)
	if has, _ := s.HasEntitlement(ctx, 7, plan.ID, at); !has {
		t.Fatal("the plan was paid for and not granted")
	}
}

func TestAnAdjustmentNeedsANoteAndAnAdminAndNeverGoesNegative(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	if _, _, err := s.AdjustWallet(ctx, 7, pay.IRT, 50, 99, "  "); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("no note: %v", err)
	}
	if _, _, err := s.AdjustWallet(ctx, 7, pay.IRT, 50, 0, "gift"); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("no admin: %v", err)
	}
	if _, after, err := s.AdjustWallet(store.WithActor(ctx, 99, "web"), 7, pay.IRT, 50, 99, "welcome gift"); err != nil || after != 50 {
		t.Fatalf("%d %v", after, err)
	}
	if _, _, err := s.AdjustWallet(ctx, 7, pay.IRT, -51, 99, "too much"); !errors.Is(err, store.ErrInsufficientFunds) {
		t.Fatalf("overdraw: %v", err)
	}
	rows, _ := s.WalletLedger(ctx, 7, "", 0, 10)
	if len(rows) != 1 || rows[0].Actor != 99 || rows[0].Note != "welcome gift" || rows[0].Reason != store.ReasonAdminAdjust {
		t.Fatalf("ledger: %+v", rows)
	}
	audit, _ := s.AuditLog(ctx, 10, 0)
	found := false
	for _, a := range audit {
		found = found || (a.Action == "wallet.adjust" && a.Actor == 99)
	}
	if !found {
		t.Fatalf("the adjustment is not in the audit log: %+v", audit)
	}
	sumsMatch(t, s, 7)
}

func TestARefundCanGoBackToTheWalletOnce(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	p, err := storetest.CreatePayment(ctx, s, 7, plan.ID, pay.Card, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := storetest.ConfirmPayment(ctx, s, p.ID, 99, "", at); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := s.RefundPaymentToWallet(ctx, p.ID, 99, at); err != nil {
			t.Fatal(err)
		}
	}
	if got := balance(t, s, 7); got != plan.PriceMinor {
		t.Fatalf("balance = %d, want the price %d once", got, plan.PriceMinor)
	}
	if has, _ := s.HasEntitlement(ctx, 7, plan.ID, at); has {
		t.Fatal("the refunded plan is still granted")
	}
	rows, _ := s.WalletLedger(ctx, 7, "", 0, 10)
	if len(rows) != 1 || rows[0].Reason != store.ReasonRefund || rows[0].Ref != "plan:"+itoa(plan.ID) {
		t.Fatalf("ledger: %+v", rows)
	}
	// A top-up cannot be refunded into the wallet it filled.
	tp := topup(t, s, 7, 10)
	_, _, _ = storetest.ConfirmPayment(ctx, s, tp.ID, 99, "", at)
	if _, _, err := s.RefundPaymentToWallet(ctx, tp.ID, 99, at); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("topup to wallet: %v", err)
	}
	sumsMatch(t, s, 7)
}

func TestRefundingASpentTopupIsRefused(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	tp := topup(t, s, 7, 100)
	_, _, _ = storetest.ConfirmPayment(ctx, s, tp.ID, 99, "", at)
	if _, _, err := s.AdjustWallet(ctx, 7, pay.IRT, -60, 99, "spent elsewhere"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.RefundPayment(ctx, tp.ID, 99, at); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a top-up that was spent must not be refunded: %v", err)
	}
	if got := balance(t, s, 7); got != 40 {
		t.Fatalf("balance = %d", got)
	}
	// Unspent, it reverses cleanly.
	_, _, _ = s.AdjustWallet(ctx, 7, pay.IRT, 60, 99, "back")
	if _, ch, err := s.RefundPayment(ctx, tp.ID, 99, at); err != nil || !ch {
		t.Fatalf("%v %v", ch, err)
	}
	if got := balance(t, s, 7); got != 0 {
		t.Fatalf("balance after reversal = %d", got)
	}
	sumsMatch(t, s, 7)
}
