package store_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

// resetPay clears Lane P's tables for the instances the tests use.
func resetPay(t *testing.T) {
	t.Helper()
	_, owner := dsns(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, owner)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, inst := range []string{"inst_A", "inst_B", "inst_bot", "inst-1"} {
		if _, err := conn.Exec(ctx, `select set_config('uploader.instance', $1, false)`, inst); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Exec(ctx, `update codes set entitlement = null; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from discount_uses; delete from discount_selections; delete from discount_codes; delete from code_tries; delete from referral_rewards; delete from payments; delete from subscriptions; delete from gateway_secrets; delete from sub_plans`); err != nil {
			t.Fatalf("reset pay %s: %v", inst, err)
		}
	}
}

func payStore(t *testing.T, inst string) *store.Store {
	s := open(t, inst)
	resetPay(t)
	return s
}

func mkPlan(t *testing.T, s *store.Store, days int) pay.Plan {
	t.Helper()
	p, err := s.CreatePlan(context.Background(), pay.Plan{Title: "Monthly", PriceMinor: 50000, Currency: pay.IRT, DurationDays: days, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

const keyHex = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

func TestConfirmIsIdempotentAndGrantsOnce(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	p, err := storetest.CreatePayment(ctx, s, 7, plan.ID, pay.Card, "abc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.SubmitReference(ctx, s, p.ID, 7, "REF-1"); err != nil {
		t.Fatal(err)
	}
	// Two admins press Confirm at the same moment.
	var wg sync.WaitGroup
	var mu sync.Mutex
	changed := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(by int64) {
			defer wg.Done()
			_, ch, err := storetest.ConfirmPayment(ctx, s, p.ID, by, "", at)
			if err != nil {
				t.Errorf("confirm: %v", err)
				return
			}
			if ch {
				mu.Lock()
				changed++
				mu.Unlock()
			}
		}(int64(100 + i))
	}
	wg.Wait()
	if changed != 1 {
		t.Fatalf("%d confirms changed state, want exactly 1", changed)
	}
	subs, _ := s.UserSubscriptions(ctx, 7, at)
	if len(subs) != 1 || !subs[0].ExpiresAt.Equal(at.AddDate(0, 0, 30)) {
		t.Fatalf("subscription granted more or less than once: %+v", subs)
	}
}

func TestDuplicateReferenceCreditsOnce(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	a, _ := storetest.CreatePayment(ctx, s, 7, plan.ID, pay.Card, "")
	b, _ := storetest.CreatePayment(ctx, s, 8, plan.ID, pay.Card, "")
	if _, err := storetest.SubmitReference(ctx, s, a.ID, 7, "SAME"); err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.SubmitReference(ctx, s, b.ID, 8, "SAME"); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("a replayed reference was accepted: %v", err)
	}
	// Another user cannot attach a reference to someone else's payment.
	if _, err := storetest.SubmitReference(ctx, s, a.ID, 99, "OTHER"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("foreign submit: %v", err)
	}
	// After a rejection the reference is free again.
	if _, _, err := storetest.RejectPayment(ctx, s, a.ID, 1, at); err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.SubmitReference(ctx, s, b.ID, 8, "SAME"); err != nil {
		t.Fatalf("a rejected reference stayed reserved: %v", err)
	}
}

func TestStateMachineAndRefund(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	p, _ := storetest.CreatePayment(ctx, s, 7, plan.ID, pay.Stars, "")
	if _, _, err := storetest.ConfirmPayment(ctx, s, p.ID, 0, "CH-1", at); err != nil {
		t.Fatal(err)
	}
	// confirmed -> rejected is not allowed
	if _, _, err := storetest.RejectPayment(ctx, s, p.ID, 1, at); !errors.Is(err, store.ErrNotPending) {
		t.Fatalf("rejected a confirmed payment: %v", err)
	}
	// The same Stars charge cannot confirm a second payment.
	q, _ := storetest.CreatePayment(ctx, s, 7, plan.ID, pay.Stars, "")
	if _, _, err := storetest.ConfirmPayment(ctx, s, q.ID, 0, "CH-1", at); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("reused charge id: %v", err)
	}
	if ok, _ := s.HasEntitlement(ctx, 7, 0, at); !ok {
		t.Fatal("not entitled after confirm")
	}
	out, changed, err := s.RefundPayment(ctx, p.ID, 1, at.Add(time.Hour))
	if err != nil || !changed || out.Status != pay.Refunded {
		t.Fatalf("refund: %+v %v %v", out, changed, err)
	}
	if ok, _ := s.HasEntitlement(ctx, 7, 0, at.Add(time.Hour)); ok {
		t.Fatal("still entitled after refund")
	}
	if _, changed, _ := s.RefundPayment(ctx, p.ID, 1, at); changed {
		t.Fatal("second refund changed state")
	}
}

func TestExpiryAndExtension(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan := mkPlan(t, s, 10)
	other, _ := s.CreatePlan(ctx, pay.Plan{Title: "Other", PriceMinor: 1, Currency: pay.IRT, DurationDays: 5, Active: true})
	if _, err := s.GrantPlan(ctx, 7, plan.ID, 1, at); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.HasEntitlement(ctx, 7, plan.ID, at.AddDate(0, 0, 9)); !ok {
		t.Fatal("expired early")
	}
	if ok, _ := s.HasEntitlement(ctx, 7, plan.ID, at.AddDate(0, 0, 11)); ok {
		t.Fatal("expired subscription still entitles")
	}
	if ok, _ := s.HasEntitlement(ctx, 7, other.ID, at); ok {
		t.Fatal("a different plan entitles")
	}
	// buying again while active extends from the old expiry
	if _, err := s.GrantPlan(ctx, 7, plan.ID, 1, at.AddDate(0, 0, 4)); err != nil {
		t.Fatal(err)
	}
	subs, _ := s.UserSubscriptions(ctx, 7, at)
	if len(subs) != 1 || !subs[0].ExpiresAt.Equal(at.AddDate(0, 0, 20)) {
		t.Fatalf("extension: %+v", subs)
	}
}

func TestPlanDeleteGuardsAndEntitlement(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	plan := mkPlan(t, s, 30)
	c := newCode(t, "pc1", "paid-one", "Paid")
	if err := s.SaveCode(ctx, c); err != nil {
		t.Fatal(err)
	}
	if err := s.SetEntitlement(ctx, "pc1", "plan:"+itoa(plan.ID)); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePlan(ctx, plan.ID); !errors.Is(err, store.ErrPlanInUse) {
		t.Fatalf("deleted a plan a code needs: %v", err)
	}
	if err := s.SetEntitlement(ctx, "pc1", "gold"); err == nil {
		t.Fatal("a free-text entitlement was stored")
	}
	if err := s.SetEntitlement(ctx, "pc1", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePlan(ctx, plan.ID); err != nil {
		t.Fatalf("delete unused plan: %v", err)
	}
}

func itoa(n int64) string {
	return strings.TrimSpace(strings.Repeat(" ", 0) + pay.FormatPrice(n, pay.IRT))
}
