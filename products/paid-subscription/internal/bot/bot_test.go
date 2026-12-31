package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/paid-subscription/internal/domain"
	"github.com/mrjvadi/products/paid-subscription/internal/i18n"
	"github.com/mrjvadi/products/paid-subscription/internal/ports"
	"github.com/mrjvadi/products/paid-subscription/internal/ratelimit"
	"github.com/mrjvadi/products/paid-subscription/internal/service"
	"github.com/mrjvadi/products/paid-subscription/internal/store"
)

func fixture(t *testing.T) (*Bot, *ports.FakeTelegram, domain.Plan) {
	t.Helper()
	st := store.NewMemory()
	tg := &ports.FakeTelegram{}
	n := 0
	svc := &service.Service{Store: st, Bus: &ports.FakeBus{},
		Botpay: &ports.FakeBotpay{OK: true}, Kit: &ports.FakeKit{}, TG: tg,
		NewID: func(p string) string { n++; return fmt.Sprintf("%s%d", p, n) }}
	svc.CreateInstance("inst-a", 1001, domain.TierPaid)
	_, _ = svc.UpdateSettings("inst-a", 3, 3, true)
	ch, _ := svc.AddChannel("inst-a", -1001, "VIP", true, true)
	plan, _ := svc.AddPlan("inst-a", ch.ID, "ماهانه", 30, 10000, "IRT", 0)
	b := &Bot{Svc: svc, Store: st, TG: tg, InstanceID: "inst-a",
		Secret: []byte("test-secret"), Limit: ratelimit.New(100, 100, time.Now)}
	return b, tg, plan
}

func TestCallbackAnsweredFirstAndNavigationEdits(t *testing.T) {
	b, tg, _ := fixture(t)
	ctx := context.Background()
	data := b.Sign(42, "plans", "0")
	if err := b.HandleCallback(ctx, "cb1", 42, 10, i18n.FA, data); err != nil {
		t.Fatal(err)
	}
	if len(tg.Calls) < 2 || tg.Calls[0] != "answer" || tg.Calls[1] != "edit" {
		t.Fatalf("want answer then edit, got %v", tg.Calls)
	}
	if len(tg.Sent) != 0 {
		t.Fatal("navigation sent a new message instead of editing")
	}
}

func TestForgedCallbackRejected(t *testing.T) {
	b, tg, plan := fixture(t)
	ctx := context.Background()
	// Forged signature, and a valid signature replayed by another user.
	for _, data := range []string{
		"ps:buy:" + plan.ID + ":deadbeefdeadbeef",
		b.Sign(999, "buy", plan.ID), // signed for user 999, pressed by 42
		"ps:buy:" + plan.ID,
		"garbage",
	} {
		tg.Calls = nil
		if err := b.HandleCallback(ctx, "cb", 42, 10, i18n.EN, data); err != nil {
			t.Fatal(err)
		}
		if len(b.Store.Orders("inst-a")) != 0 {
			t.Fatalf("forged callback %q created an order", data)
		}
		if len(tg.Edited) == 0 || !strings.Contains(tg.Edited[len(tg.Edited)-1].Text, "old and no longer works") {
			t.Fatalf("forged callback not answered with stale menu: %+v", tg.Edited)
		}
	}
}

func TestReceiptIsNewMessage(t *testing.T) {
	b, tg, plan := fixture(t)
	ctx := context.Background()
	order, err := b.Svc.CreateOrder(ctx, "inst-a", 42, plan.ID, "", "r1")
	if err != nil {
		t.Fatal(err)
	}
	if err := b.OnKitPaid(ctx, order.ID, "pay-1", i18n.FA); err != nil {
		t.Fatal(err)
	}
	if len(tg.Sent) != 1 {
		t.Fatalf("receipt must be exactly one new message, sent=%d", len(tg.Sent))
	}
	msg := tg.Sent[0]
	if !strings.Contains(msg.Text, "پرداختت تأیید شد") {
		t.Fatalf("receipt text: %q", msg.Text)
	}
	foundLink := false
	for _, row := range msg.Buttons {
		for _, btn := range row {
			if btn.URL != "" {
				foundLink = true
			}
		}
	}
	if !foundLink {
		t.Fatal("receipt has no join link button")
	}
}

func TestPremiumFallback(t *testing.T) {
	b, tg, _ := fixture(t)
	b.Premium = true
	tg.PremiumReject = true
	ctx := context.Background()
	if err := b.HandleCallback(ctx, "cb", 42, 10, i18n.FA, b.Sign(42, "home", "")); err != nil {
		t.Fatal(err)
	}
	// Styled edit rejected -> plain edit delivered, user saw no error.
	joined := strings.Join(tg.Calls, ",")
	if !strings.Contains(joined, "edit_rejected_premium") || !strings.HasSuffix(joined, "edit") {
		t.Fatalf("premium fallback calls: %v", tg.Calls)
	}
}

func TestRateLimitAndSettingsOwnerOnly(t *testing.T) {
	b, tg, _ := fixture(t)
	b.Limit = ratelimit.New(0, 1, time.Now)
	ctx := context.Background()
	_ = b.HandleCallback(ctx, "cb1", 42, 10, i18n.FA, b.Sign(42, "plans", "0"))
	_ = b.HandleCallback(ctx, "cb2", 42, 10, i18n.FA, b.Sign(42, "plans", "0"))
	last := tg.Edited[len(tg.Edited)-1].Text
	if !strings.Contains(last, "صبر") {
		t.Fatalf("rate limit message missing: %q", last)
	}
	// Non-owner cannot see/change settings.
	b.Limit = ratelimit.New(100, 100, time.Now)
	_ = b.HandleCallback(ctx, "cb3", 42, 10, i18n.FA, b.Sign(42, "settings", ""))
	if strings.Contains(tg.Edited[len(tg.Edited)-1].Text, "مهلت ارفاقی") {
		t.Fatal("settings leaked to non-owner")
	}
	_ = b.HandleCallback(ctx, "cb4", 1001, 10, i18n.FA, b.Sign(1001, "grace", "+1"))
	inst, _ := b.Store.Instance("inst-a")
	if inst.GraceDays != 4 {
		t.Fatalf("owner grace change not applied: %d", inst.GraceDays)
	}
}
