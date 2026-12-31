package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mrjvadi/products/paid-subscription/internal/domain"
	"github.com/mrjvadi/products/paid-subscription/internal/ports"
	"github.com/mrjvadi/products/paid-subscription/internal/store"
)

type fixture struct {
	svc  *Service
	tg   *ports.FakeTelegram
	kit  *ports.FakeKit
	bus  *ports.FakeBus
	now  time.Time
	plan domain.Plan
	ch   domain.Channel
}

func newFixture(t *testing.T, tier domain.Tier) *fixture {
	t.Helper()
	f := &fixture{tg: &ports.FakeTelegram{}, kit: &ports.FakeKit{}, bus: &ports.FakeBus{},
		now: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	n := 0
	f.svc = &Service{
		Store: store.NewMemory(), Bus: f.bus, Botpay: &ports.FakeBotpay{OK: true},
		Kit: f.kit, TG: f.tg,
		Now:   func() time.Time { return f.now },
		NewID: func(p string) string { n++; return fmt.Sprintf("%s%d", p, n) },
	}
	f.svc.CreateInstance("inst-a", 1001, tier)
	_, _ = f.svc.UpdateSettings("inst-a", 3, 3, true)
	ch, err := f.svc.AddChannel("inst-a", -1001, "VIP", true, true)
	if err != nil {
		t.Fatal(err)
	}
	f.ch = ch
	plan, err := f.svc.AddPlan("inst-a", ch.ID, "ماهانه", 30, 10000, "IRT", 0)
	if err != nil {
		t.Fatal(err)
	}
	f.plan = plan
	return f
}

func (f *fixture) buy(t *testing.T, user int64) domain.Subscription {
	t.Helper()
	ctx := context.Background()
	order, err := f.svc.CreateOrder(ctx, "inst-a", user, f.plan.ID, "", fmt.Sprintf("k-%d-%d", user, f.now.Unix()))
	if err != nil {
		t.Fatal(err)
	}
	sub, err := f.svc.ConfirmKitPaid(ctx, "inst-a", order.ID, "pay-1")
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func TestPurchaseActivatesOnlyAfterKitPaid(t *testing.T) {
	f := newFixture(t, domain.TierPaid)
	ctx := context.Background()
	order, err := f.svc.CreateOrder(ctx, "inst-a", 42, f.plan.ID, "", "idem-1")
	if err != nil {
		t.Fatal(err)
	}
	// No subscription / no link before confirmed payment (fail-closed).
	if _, err := f.svc.Store.SubByUserChannel("inst-a", 42, f.ch.ID); err == nil {
		t.Fatal("subscription exists before payment")
	}
	if len(f.kit.Checkouts) != 1 || f.kit.Checkouts[0].AmountMinor != 10000 {
		t.Fatalf("kit checkout not opened correctly: %+v", f.kit.Checkouts)
	}
	// Double-tap: same idempotency key -> same order, one checkout.
	again, err := f.svc.CreateOrder(ctx, "inst-a", 42, f.plan.ID, "", "idem-1")
	if err != nil || again.ID != order.ID || len(f.kit.Checkouts) != 1 {
		t.Fatalf("idempotency broken: %v %+v", err, again)
	}
	sub, err := f.svc.ConfirmKitPaid(ctx, "inst-a", order.ID, "pay-1")
	if err != nil {
		t.Fatal(err)
	}
	if sub.Status != domain.SubActive || !sub.ExpiresAt.Equal(f.now.Add(30*24*time.Hour)) {
		t.Fatalf("bad sub %+v", sub)
	}
	// Repeated kit callback: same sub, no double extension.
	sub2, err := f.svc.ConfirmKitPaid(ctx, "inst-a", order.ID, "pay-1")
	if err != nil || !sub2.ExpiresAt.Equal(sub.ExpiresAt) {
		t.Fatalf("double activation: %v %+v", err, sub2)
	}
	if !f.bus.Has("subscription.activated") {
		t.Fatal("NATS event not published")
	}
}

func TestLatePaymentRefundedNotActivated(t *testing.T) {
	f := newFixture(t, domain.TierPaid)
	ctx := context.Background()
	order, _ := f.svc.CreateOrder(ctx, "inst-a", 42, f.plan.ID, "", "late-1")
	f.now = f.now.Add(OrderTTL + time.Minute)
	if _, err := f.svc.ConfirmKitPaid(ctx, "inst-a", order.ID, "pay-late"); !errors.Is(err, ErrOrderClosed) {
		t.Fatalf("want ErrOrderClosed, got %v", err)
	}
	if len(f.kit.Refunds) != 1 {
		t.Fatalf("kit refund not requested: %v", f.kit.Refunds)
	}
	if _, err := f.svc.Store.SubByUserChannel("inst-a", 42, f.ch.ID); err == nil {
		t.Fatal("late payment activated a subscription")
	}
}

func TestInviteBoundToBuyer(t *testing.T) {
	f := newFixture(t, domain.TierPaid)
	ctx := context.Background()
	sub := f.buy(t, 42)
	grant, err := f.svc.IssueInvite(ctx, "inst-a", sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	// Forwarded link: stranger declined.
	ok, err := f.svc.HandleJoinRequest(ctx, "inst-a", f.ch.ChatID, 999)
	if err != nil || ok {
		t.Fatalf("stranger approved: %v %v", ok, err)
	}
	// Buyer approved exactly once.
	ok, err = f.svc.HandleJoinRequest(ctx, "inst-a", f.ch.ChatID, 42)
	if err != nil || !ok {
		t.Fatalf("buyer not approved: %v %v", ok, err)
	}
	ok, _ = f.svc.HandleJoinRequest(ctx, "inst-a", f.ch.ChatID, 42)
	if ok {
		t.Fatal("grant reused")
	}
	g, _ := f.svc.Store.Grant("inst-a", grant.ID)
	if g.DeclinedCount != 1 || g.UsedAt == nil || !g.Revoked {
		t.Fatalf("grant state wrong: %+v", g)
	}
	// Expired grant declines even the buyer.
	sub2 := f.buy(t, 43)
	if _, err := f.svc.IssueInvite(ctx, "inst-a", sub2.ID); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(InviteTTL + time.Minute)
	ok, _ = f.svc.HandleJoinRequest(ctx, "inst-a", f.ch.ChatID, 43)
	if ok {
		t.Fatal("expired invite approved")
	}
}

func TestTrialOnceAndGraceRenewal(t *testing.T) {
	f := newFixture(t, domain.TierPaid)
	ctx := context.Background()
	sub, err := f.svc.StartTrial(ctx, "inst-a", 7, f.ch.ID)
	if err != nil || sub.Status != domain.SubTrial {
		t.Fatalf("trial: %v %+v", err, sub)
	}
	if _, err := f.svc.StartTrial(ctx, "inst-a", 7, f.ch.ID); !errors.Is(err, ErrTrialUsed) {
		t.Fatalf("second trial: %v", err)
	}
	// Expire into grace, then renew: counts from old expiry, not from now.
	f.now = sub.ExpiresAt.Add(48 * time.Hour)
	res := f.svc.Sweep(ctx)
	if res.ToGrace != 1 {
		t.Fatalf("expected grace transition, %+v", res)
	}
	order, err := f.svc.CreateOrder(ctx, "inst-a", 7, f.plan.ID, "", "renew-1")
	if err != nil {
		t.Fatal(err)
	}
	renewed, err := f.svc.ConfirmKitPaid(ctx, "inst-a", order.ID, "pay-r")
	if err != nil {
		t.Fatal(err)
	}
	want := sub.ExpiresAt.Add(30 * 24 * time.Hour)
	if !renewed.ExpiresAt.Equal(want) {
		t.Fatalf("grace renewal expiry = %v, want %v", renewed.ExpiresAt, want)
	}
}

func TestSweepRemindersGraceRemovalAndKickRetry(t *testing.T) {
	f := newFixture(t, domain.TierPaid)
	ctx := context.Background()
	sub := f.buy(t, 42)
	if _, err := f.svc.IssueInvite(ctx, "inst-a", sub.ID); err != nil {
		t.Fatal(err)
	}
	if ok, _ := f.svc.HandleJoinRequest(ctx, "inst-a", f.ch.ChatID, 42); !ok {
		t.Fatal("join failed")
	}
	// 3-day reminder, deduped across sweeps.
	f.now = sub.ExpiresAt.Add(-72 * time.Hour)
	if res := f.svc.Sweep(ctx); len(res.RemindersDue) != 1 || res.RemindersDue[0].Kind != "3d" {
		t.Fatalf("3d reminder: %+v", res)
	}
	if res := f.svc.Sweep(ctx); len(res.RemindersDue) != 0 {
		t.Fatalf("reminder duplicated: %+v", res)
	}
	// Past grace: kick failure keeps sub un-removed for retry (fail-closed).
	f.now = sub.ExpiresAt.Add(4 * 24 * time.Hour)
	f.tg.KickErr = errors.New("telegram down")
	res := f.svc.Sweep(ctx)
	if res.RemoveFailed != 1 || res.Removed != 0 {
		t.Fatalf("kick failure handling: %+v", res)
	}
	got, _ := f.svc.Store.Sub("inst-a", sub.ID)
	if got.Status == domain.SubRemoved {
		t.Fatal("marked removed although kick failed")
	}
	f.tg.KickErr = nil
	res = f.svc.Sweep(ctx)
	if res.Removed != 1 || len(f.tg.Kicked) != 1 {
		t.Fatalf("removal after retry: %+v kicked=%v", res, f.tg.Kicked)
	}
}

func TestFailClosedSales(t *testing.T) {
	f := newFixture(t, domain.TierPaid)
	ctx := context.Background()
	// Channel loses admin -> no sale.
	if err := f.svc.SetChannelHealth(ctx, "inst-a", f.ch.ID, false, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateOrder(ctx, "inst-a", 42, f.plan.ID, "", "x1"); !errors.Is(err, ErrUnhealthy) {
		t.Fatalf("unhealthy sale: %v", err)
	}
	if !f.bus.Has("channel.admin_lost") {
		t.Fatal("admin_lost event missing")
	}
	_ = f.svc.SetChannelHealth(ctx, "inst-a", f.ch.ID, true, true)
	// Botpay entitlement error -> no sale.
	f.svc.Botpay = &ports.FakeBotpay{Err: errors.New("nats down")}
	if _, err := f.svc.CreateOrder(ctx, "inst-a", 42, f.plan.ID, "", "x2"); !errors.Is(err, ErrNotEntitled) {
		t.Fatalf("entitlement fail-open: %v", err)
	}
}

func TestTierLimitsCapacityDiscount(t *testing.T) {
	f := newFixture(t, domain.TierFree)
	ctx := context.Background()
	inst, _ := f.svc.Store.Instance("inst-a")
	if !inst.AdsEnabled {
		t.Fatal("free tier must carry platform ads")
	}
	if _, err := f.svc.AddChannel("inst-a", -2002, "second", true, true); !errors.Is(err, ErrLimit) {
		t.Fatalf("free channel limit: %v", err)
	}
	// Capacity 1 plan: second buyer refused, renewal seat not double-counted.
	plan, err := f.svc.AddPlan("inst-a", f.ch.ID, "محدود", 30, 5000, "IRT", 1)
	if err != nil {
		t.Fatal(err)
	}
	_ = f.svc.AddDiscount("inst-a", "OFF20", 20, 1, time.Time{})
	o1, err := f.svc.CreateOrder(ctx, "inst-a", 1, plan.ID, "OFF20", "c1")
	if err != nil || o1.AmountMinor != 4000 {
		t.Fatalf("discount: %v %+v", err, o1)
	}
	if _, err := f.svc.ConfirmKitPaid(ctx, "inst-a", o1.ID, "p1"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateOrder(ctx, "inst-a", 2, plan.ID, "", "c2"); !errors.Is(err, ErrPlanFull) {
		t.Fatalf("capacity: %v", err)
	}
	if _, err := f.svc.CreateOrder(ctx, "inst-a", 3, plan.ID, "NOPE", "c3"); err == nil {
		t.Fatal("bad discount accepted") // full or discount error, never an order
	}
}

// TestInstanceIsolation: two instances with identical chat/plan shapes must
// never read or mutate each other's data.
func TestInstanceIsolation(t *testing.T) {
	f := newFixture(t, domain.TierPaid)
	ctx := context.Background()
	f.svc.CreateInstance("inst-b", 2002, domain.TierPaid)
	chB, err := f.svc.AddChannel("inst-b", -1001, "VIP-B", true, true) // same chat id
	if err != nil {
		t.Fatal(err)
	}
	planB, err := f.svc.AddPlan("inst-b", chB.ID, "ماهانه", 30, 777, "IRT", 0)
	if err != nil {
		t.Fatal(err)
	}
	subA := f.buy(t, 42)
	// Cross-instance reads fail.
	if _, err := f.svc.Store.Plan("inst-b", f.plan.ID); err == nil {
		t.Fatal("inst-b read inst-a plan")
	}
	if _, err := f.svc.Store.Sub("inst-b", subA.ID); err == nil {
		t.Fatal("inst-b read inst-a subscription")
	}
	// Buying inst-b's plan as inst-a fails; paying inst-a order via inst-b fails.
	if _, err := f.svc.CreateOrder(ctx, "inst-a", 42, planB.ID, "", "cross-1"); err == nil {
		t.Fatal("cross-instance order created")
	}
	orderA, _ := f.svc.CreateOrder(ctx, "inst-a", 43, f.plan.ID, "", "cross-2")
	if _, err := f.svc.ConfirmKitPaid(ctx, "inst-b", orderA.ID, "pay-x"); err == nil {
		t.Fatal("cross-instance payment confirmed")
	}
	// Trial claim in A does not block B, and vice versa.
	_, _ = f.svc.UpdateSettings("inst-b", 3, 3, true)
	if _, err := f.svc.StartTrial(ctx, "inst-a", 55, f.ch.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.StartTrial(ctx, "inst-b", 55, chB.ID); err != nil {
		t.Fatalf("trial leaked across instances: %v", err)
	}
	// Stats are per-instance.
	if st := f.svc.Stats("inst-b"); st.OrdersPaid != 0 || st.Channels != 1 {
		t.Fatalf("stats leaked: %+v", st)
	}
	if st := f.svc.Stats("inst-a"); st.OrdersPaid != 1 {
		t.Fatalf("stats wrong for A: %+v", st)
	}
	// Join request on B cannot approve A's grant (same chat id!).
	if _, err := f.svc.IssueInvite(ctx, "inst-a", subA.ID); err != nil {
		t.Fatal(err)
	}
	ok, _ := f.svc.HandleJoinRequest(ctx, "inst-b", -1001, 42)
	if ok {
		t.Fatal("inst-b approved inst-a invite")
	}
}
