package ledger

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/model"
)

func newLedger() (*Ledger, *time.Time) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	return New(func() time.Time { return now }), &now
}

func reserve(l *Ledger, inst, key string, user int64) error {
	_, err := l.Reserve(ReserveRequest{InstanceID: inst, Key: key, UserID: user, Tier: model.TierChatLight})
	return err
}

func TestAtomicReserveConcurrentDoubleSpend(t *testing.T) {
	l, _ := newLedger()
	l.Grant("inst-a", 7, model.TierChatLight, 10, model.SourceOwnerGrant, "g1", time.Time{})
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if reserve(l, "inst-a", fmt.Sprintf("k%d", i), 7) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if ok != 10 {
		t.Fatalf("successful reserves = %d, want exactly 10 (no double-spend)", ok)
	}
	if bal := l.Balance("inst-a", 7, model.TierChatLight); bal != 0 {
		t.Fatalf("balance = %d, want 0", bal)
	}
}

func TestReserveIdempotentRetryNoDoubleCharge(t *testing.T) {
	l, _ := newLedger()
	l.Grant("inst-a", 7, model.TierChatLight, 3, model.SourceOwnerGrant, "g1", time.Time{})
	for i := 0; i < 3; i++ {
		if err := reserve(l, "inst-a", "upd:42", 7); err != nil {
			t.Fatal(err)
		}
	}
	if bal := l.Balance("inst-a", 7, model.TierChatLight); bal != 2 {
		t.Fatalf("balance after retries = %d, want 2 (charged once)", bal)
	}
	// Same key, different user: conflict, never a charge.
	if err := reserve(l, "inst-a", "upd:42", 8); !errors.Is(err, ErrConflict) {
		t.Fatalf("key reuse err = %v, want ErrConflict", err)
	}
}

func TestSettleAndRefundIdempotent(t *testing.T) {
	l, _ := newLedger()
	l.Grant("inst-a", 7, model.TierChatLight, 2, model.SourceOwnerGrant, "g1", time.Time{})
	_ = reserve(l, "inst-a", "a", 7)
	_ = reserve(l, "inst-a", "b", 7)
	if err := l.Settle("inst-a", "a", 100, "ans"); err != nil {
		t.Fatal(err)
	}
	if err := l.Settle("inst-a", "a", 100, "ans"); err != nil {
		t.Fatalf("second settle must be no-op: %v", err)
	}
	if err := l.Refund("inst-a", "a"); !errors.Is(err, ErrConflict) {
		t.Fatalf("refund of settled = %v, want ErrConflict", err)
	}
	if err := l.Refund("inst-a", "b"); err != nil {
		t.Fatal(err)
	}
	if err := l.Refund("inst-a", "b"); err != nil {
		t.Fatalf("second refund must be no-op: %v", err)
	}
	if bal := l.Balance("inst-a", 7, model.TierChatLight); bal != 1 {
		t.Fatalf("balance = %d, want 1 (one settled, one refunded)", bal)
	}
}

func TestInstanceIsolation(t *testing.T) {
	l, _ := newLedger()
	// Same user id, same idempotency key, two instances.
	l.Grant("inst-a", 7, model.TierChatLight, 5, model.SourceOwnerGrant, "g", time.Time{})
	l.Grant("inst-b", 7, model.TierChatLight, 1, model.SourceOwnerGrant, "g", time.Time{})
	if err := reserve(l, "inst-a", "upd:1", 7); err != nil {
		t.Fatal(err)
	}
	if err := reserve(l, "inst-b", "upd:1", 7); err != nil {
		t.Fatalf("same key in other instance must be independent: %v", err)
	}
	if err := reserve(l, "inst-b", "upd:2", 7); !errors.Is(err, ErrNoCredit) {
		t.Fatalf("inst-b second reserve = %v, want ErrNoCredit (its own balance)", err)
	}
	if bal := l.Balance("inst-a", 7, model.TierChatLight); bal != 4 {
		t.Fatalf("inst-a balance = %d, want 4 (untouched by inst-b)", bal)
	}
	// Refund in one instance never touches the other.
	_ = l.Refund("inst-a", "upd:1")
	if bal := l.Balance("inst-b", 7, model.TierChatLight); bal != 0 {
		t.Fatalf("inst-b balance = %d, want 0", bal)
	}
	if _, found := l.Get("inst-b", "upd:1"); !found {
		t.Fatal("inst-b reservation must still exist")
	}
	statsA, statsB := l.Stats("inst-a"), l.Stats("inst-b")
	if statsA.OpenCredit[model.TierChatLight] != 5 || statsB.OpenCredit[model.TierChatLight] != 0 {
		t.Fatalf("stats leak across instances: A=%v B=%v", statsA.OpenCredit, statsB.OpenCredit)
	}
}

func TestGrantIdempotentAndExpiry(t *testing.T) {
	l, now := newLedger()
	if !l.Grant("inst-a", 7, model.TierChatLight, 5, model.SourceMonthlyPool, "monthly:2026-12", time.Time{}) {
		t.Fatal("first grant should add")
	}
	if l.Grant("inst-a", 7, model.TierChatLight, 5, model.SourceMonthlyPool, "monthly:2026-12", time.Time{}) {
		t.Fatal("same-ref grant must be a no-op")
	}
	*now = now.Add(model.CreditExpiry + time.Hour)
	if bal := l.Balance("inst-a", 7, model.TierChatLight); bal != 0 {
		t.Fatalf("expired balance = %d, want 0", bal)
	}
	if err := reserve(l, "inst-a", "late", 7); !errors.Is(err, ErrNoCredit) {
		t.Fatalf("reserve on expired credit = %v, want ErrNoCredit", err)
	}
}

func TestDailyCapsAndCostCap(t *testing.T) {
	l, _ := newLedger()
	l.Grant("inst-a", 7, model.TierChatLight, 100, model.SourceOwnerGrant, "g", time.Time{})
	req := ReserveRequest{
		InstanceID: "inst-a", UserID: 7, Tier: model.TierChatLight,
		WorstCostMicroUSD: 600, DailyUserCap: 2, DailyCostCapMicroUSD: 1000,
	}
	req.Key = "1"
	if _, err := l.Reserve(req); err != nil {
		t.Fatal(err)
	}
	req.Key = "2"
	if _, err := l.Reserve(req); !errors.Is(err, ErrCostCap) {
		t.Fatalf("second reserve = %v, want ErrCostCap (600+600 > 1000)", err)
	}
	// Refund frees both caps.
	_ = l.Refund("inst-a", "1")
	req.Key = "3"
	if _, err := l.Reserve(req); err != nil {
		t.Fatalf("after refund reserve should pass: %v", err)
	}
	req.Key, req.DailyCostCapMicroUSD = "4", 0
	if _, err := l.Reserve(req); err != nil {
		t.Fatal(err)
	}
	req.Key = "5"
	if _, err := l.Reserve(req); !errors.Is(err, ErrDailyCap) {
		t.Fatalf("over user cap = %v, want ErrDailyCap", err)
	}
}

func TestDailyQuotaSpentFirstAndSweep(t *testing.T) {
	l, now := newLedger()
	l.Grant("inst-a", 7, model.TierChatLight, 5, model.SourceOwnerGrant, "g", time.Time{})
	end := now.Add(2 * time.Hour)
	l.Grant("inst-a", 7, model.TierChatLight, 1, model.SourceDailyQuota, "d", end)
	res, err := l.Reserve(ReserveRequest{InstanceID: "inst-a", Key: "k", UserID: 7, Tier: model.TierChatLight})
	if err != nil {
		t.Fatal(err)
	}
	if !res.FromDailyQuota {
		t.Fatal("daily quota must be spent before granted credit")
	}
	// Stale reservation sweep refunds it.
	*now = now.Add(30 * time.Minute)
	if n := l.SweepStale(10 * time.Minute); n != 1 {
		t.Fatalf("swept = %d, want 1", n)
	}
	if bal := l.Balance("inst-a", 7, model.TierChatLight); bal != 6 {
		t.Fatalf("balance after sweep = %d, want 6", bal)
	}
}
