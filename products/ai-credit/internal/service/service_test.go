package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/ai"
	"github.com/mrjvadi/products/ai-credit/internal/botpay"
	"github.com/mrjvadi/products/ai-credit/internal/ledger"
	"github.com/mrjvadi/products/ai-credit/internal/model"
	"github.com/mrjvadi/products/ai-credit/internal/natsbus"
)

func setup(plan model.Plan) (*Service, *ai.Mock, *natsbus.MockBus) {
	mock := &ai.Mock{}
	svc := New(ledger.New(nil), mock)
	bus := natsbus.NewMockBus()
	svc.Bus = bus
	st := model.DefaultSettings("inst-a", plan, 99)
	st.DailyFreeQuota = 2
	svc.RegisterInstance(st)
	pay := botpay.NewMock()
	pay.Set(botpay.Subscription{InstanceID: "inst-a", Active: true, Plan: string(plan), PaidUntil: time.Now().Add(30 * 24 * time.Hour)})
	svc.Botpay = pay
	_ = svc.GrantMonthlyPool("inst-a", "2026-12")
	return svc, mock, bus
}

func ask(svc *Service, user int64, tier model.Tier, prompt, key string) (AskResult, error) {
	return svc.Ask(context.Background(), AskRequest{
		InstanceID: "inst-a", UserID: user, Tier: tier, Prompt: prompt, IdempotencyKey: key,
	})
}

func TestAskHappyPathChargesOnceAndPublishes(t *testing.T) {
	svc, mock, bus := setup(model.PlanSingle)
	res, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:1")
	if err != nil {
		t.Fatal(err)
	}
	if res.BalanceLeft != 1 { // daily quota 2, one spent
		t.Fatalf("balance left = %d, want 1", res.BalanceLeft)
	}
	if mock.Calls.Load() != 1 || bus.Count(natsbus.SubjectUsageSettled) != 1 {
		t.Fatalf("provider calls=%d settled events=%d, want 1/1",
			mock.Calls.Load(), bus.Count(natsbus.SubjectUsageSettled))
	}
	// Redelivered update: same answer, no new charge or provider call.
	res2, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:1")
	if err != nil || !res2.Duplicate || res2.Text != res.Text {
		t.Fatalf("duplicate = %+v err=%v", res2, err)
	}
	if mock.Calls.Load() != 1 {
		t.Fatal("duplicate update must not call provider again")
	}
}

func TestFailClosedNoCreditNoProviderCall(t *testing.T) {
	svc, mock, bus := setup(model.PlanSingle)
	// Pro tier: user has no pro credit (pool is owner-side only).
	_, err := ask(svc, 7, model.TierChatPro, "سؤال سخت", "upd:1")
	if !errors.Is(err, ledger.ErrNoCredit) {
		t.Fatalf("err = %v, want ErrNoCredit", err)
	}
	if mock.Calls.Load() != 0 {
		t.Fatal("fail-closed violated: provider called without credit")
	}
	if bus.Count(natsbus.SubjectCreditExhausted) != 1 {
		t.Fatal("credit-exhausted event must be published for CRM")
	}
}

func TestProviderFailureRefunds(t *testing.T) {
	svc, mock, _ := setup(model.PlanSingle)
	mock.Fail = true
	if _, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:1"); !errors.Is(err, ai.ErrProvider) {
		t.Fatalf("err = %v, want ErrProvider", err)
	}
	if bal := svc.Balances("inst-a", 7)[model.TierChatLight]; bal != 2 {
		t.Fatalf("balance after failure = %d, want 2 (refunded)", bal)
	}
	// Retry with a new key succeeds and charges exactly once.
	mock.Fail = false
	if _, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:2"); err != nil {
		t.Fatal(err)
	}
	if bal := svc.Balances("inst-a", 7)[model.TierChatLight]; bal != 1 {
		t.Fatalf("balance after retry = %d, want 1", bal)
	}
}

func TestCacheSameUserOnly(t *testing.T) {
	svc, mock, _ := setup(model.PlanSingle)
	if _, err := ask(svc, 7, model.TierChatLight, "پایتخت فرانسه؟", "upd:1"); err != nil {
		t.Fatal(err)
	}
	svc.NewChat("inst-a", 7, model.TierChatLight)
	res, err := ask(svc, 7, model.TierChatLight, "پایتخت فرانسه؟", "upd:2")
	if err != nil || !res.Cached {
		t.Fatalf("repeat question should be cached: %+v %v", res, err)
	}
	if mock.Calls.Load() != 1 {
		t.Fatal("cached answer must not call provider")
	}
	// Another user asking the same thing is charged normally.
	if _, err := ask(svc, 8, model.TierChatLight, "پایتخت فرانسه؟", "upd:3"); err != nil {
		t.Fatal(err)
	}
	if mock.Calls.Load() != 2 {
		t.Fatal("cache must never cross users")
	}
}

func TestFreePlanTierRestrictionAndKillSwitch(t *testing.T) {
	svc, mock, _ := setup(model.PlanFree)
	if _, err := ask(svc, 7, model.TierImage, "یه گربه بکش", "upd:1"); !errors.Is(err, ErrTierUnavailable) {
		t.Fatalf("free plan image err = %v, want ErrTierUnavailable", err)
	}
	svc.SetTierKillSwitch(model.TierChatLight, false)
	if _, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:2"); !errors.Is(err, ErrTierUnavailable) {
		t.Fatalf("kill switch err = %v, want ErrTierUnavailable", err)
	}
	if mock.Calls.Load() != 0 {
		t.Fatal("no provider call may happen on unavailable tiers")
	}
}

func TestSubscriptionFailClosed(t *testing.T) {
	svc, mock, _ := setup(model.PlanSingle)
	pay := botpay.NewMock() // no subscription registered => inactive
	svc.Botpay = pay
	if _, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:1"); !errors.Is(err, ErrSubscription) {
		t.Fatalf("err = %v, want ErrSubscription", err)
	}
	if mock.Calls.Load() != 0 {
		t.Fatal("inactive subscription must not reach provider")
	}
}

func TestOwnerGrantFromPoolFailClosed(t *testing.T) {
	svc, _, _ := setup(model.PlanSingle)
	if err := svc.OwnerGrant("inst-a", 7, model.TierChatPro, 10, "g1"); err != nil {
		t.Fatal(err)
	}
	// Idempotent by ref: granting again with same ref adds nothing new
	// beyond the first grant's effect on the user balance check below.
	balBefore := svc.Ledger.Balance("inst-a", 7, model.TierChatPro)
	_ = svc.OwnerGrant("inst-a", 7, model.TierChatPro, 10, "g1")
	if bal := svc.Ledger.Balance("inst-a", 7, model.TierChatPro); bal != balBefore {
		t.Fatalf("duplicate grant changed balance: %d -> %d", balBefore, bal)
	}
	// Pool holds 200 pro; asking for more than the pool fails closed.
	if err := svc.OwnerGrant("inst-a", 7, model.TierChatPro, 100000, "g2"); !errors.Is(err, ledger.ErrNoCredit) {
		t.Fatalf("over-pool grant err = %v, want ErrNoCredit", err)
	}
}

func TestServiceInstanceIsolation(t *testing.T) {
	svc, _, _ := setup(model.PlanSingle)
	stB := model.DefaultSettings("inst-b", model.PlanSingle, 100)
	stB.DailyFreeQuota = 0 // no free quota in B
	svc.RegisterInstance(stB)
	pay := botpay.NewMock()
	pay.Set(botpay.Subscription{InstanceID: "inst-a", Active: true, PaidUntil: time.Now().Add(time.Hour)})
	pay.Set(botpay.Subscription{InstanceID: "inst-b", Active: true, PaidUntil: time.Now().Add(time.Hour)})
	svc.Botpay = pay
	// User 7 has daily quota in A, nothing in B.
	if _, err := svc.Ask(context.Background(), AskRequest{
		InstanceID: "inst-b", UserID: 7, Tier: model.TierChatLight,
		Prompt: "سلام", IdempotencyKey: "upd:1",
	}); !errors.Is(err, ledger.ErrNoCredit) {
		t.Fatalf("inst-b ask err = %v, want ErrNoCredit (A's credit must not leak)", err)
	}
	if _, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:1"); err != nil {
		t.Fatalf("inst-a ask should succeed: %v", err)
	}
	// Settings edit for B cannot touch A.
	stB.DailyFreeQuota = 50
	if err := svc.UpdateSettings("inst-b", stB); err != nil {
		t.Fatal(err)
	}
	if stA, _ := svc.Settings("inst-a"); stA.DailyFreeQuota != 2 {
		t.Fatalf("inst-a quota changed by inst-b edit: %d", stA.DailyFreeQuota)
	}
}

func TestRateLimitAndDailyQuotaRefresh(t *testing.T) {
	svc, _, _ := setup(model.PlanSingle)
	svc.Limiter.Limit = 2
	for i := 0; i < 2; i++ {
		if _, err := ask(svc, 7, model.TierChatLight, fmt.Sprintf("q%d", i), fmt.Sprintf("upd:%d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ask(svc, 7, model.TierChatLight, "q3", "upd:3"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("third rapid ask err = %v, want ErrRateLimited", err)
	}
	// Daily quota is idempotent within the day.
	svc.EnsureDailyQuota("inst-a", 9)
	svc.EnsureDailyQuota("inst-a", 9)
	if bal := svc.Ledger.Balance("inst-a", 9, model.TierChatLight); bal != 2 {
		t.Fatalf("daily quota granted twice: balance %d, want 2", bal)
	}
	_ = time.Now
}

func TestNilBotpayFailClosed(t *testing.T) {
	svc, mock, _ := setup(model.PlanSingle)
	svc.Botpay = nil
	if _, err := ask(svc, 7, model.TierChatLight, "سلام", "upd:nil"); !errors.Is(err, ErrSubscription) {
		t.Fatalf("nil botpay err = %v, want ErrSubscription", err)
	}
	if mock.Calls.Load() != 0 {
		t.Fatal("nil botpay must not reach provider")
	}
}
