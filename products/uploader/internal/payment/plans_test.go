package payment_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
)

func TestSettingsValidation(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	bad := "not a card"
	if err := r.svc.SaveSettings(ctx, payment.SettingsPatch{CardNumber: &bad}); !errors.Is(err, pay.ErrInvalid) {
		t.Fatalf("bad card: %v", err)
	}
	addr := "EQ-too-short"
	if err := r.svc.SaveSettings(ctx, payment.SettingsPatch{TONAddress: &addr}); !errors.Is(err, pay.ErrInvalid) {
		t.Fatalf("bad address: %v", err)
	}
	if err := r.svc.SetSecret(ctx, pay.Card, "x"); !errors.Is(err, pay.ErrInvalid) {
		t.Fatalf("secret for a non-gateway: %v", err)
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

func TestTonHashIsStillTypedText(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	addr := "UQDtonAddressForTheShopOfTheRenter1234567890"
	on := map[pay.Method]bool{pay.TONWal: true}
	if err := r.svc.SaveSettings(ctx, payment.SettingsPatch{On: on, TONAddress: &addr}); err != nil {
		t.Fatal(err)
	}
	tp, err := r.st.CreatePlan(ctx, pay.Plan{Title: "Ton", PriceMinor: 1000000000, Currency: pay.TON, DurationDays: 30, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.svc.Begin(ctx, 7, tp.ID, pay.TONWal, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "F", "U", "photo"); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("a photo for a TON payment: %v", err)
	}
	if _, err := r.svc.Submit(ctx, b.Payment.ID, 7, "0123456789abcdef0123456789abcdef"); err != nil {
		t.Fatalf("a TON hash: %v", err)
	}
}

func TestLifetimePlanGrantsAForeverSubscription(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	lp, err := r.st.CreatePlan(ctx, pay.Plan{Title: "Forever", PriceMinor: 90000, Currency: pay.IRT, DurationDays: pay.LifetimeDays, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := r.st.Plan(ctx, lp.ID); got.DurationDays != 0 || !got.Lifetime() {
		t.Fatalf("a lifetime plan must read back as 0 days: %+v", got)
	}
	p, err := r.svc.Grant(ctx, 7, lp.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.note.list[len(r.note.list)-1].text, payment.LifetimeText) {
		t.Fatalf("the payer must be told it is lifetime: %q", r.note.list[len(r.note.list)-1].text)
	}
	subs, _ := r.st.UserSubscriptions(ctx, 7, *clock)
	if len(subs) != 1 || !pay.IsForever(subs[0].ExpiresAt) {
		t.Fatalf("subscription: %+v", subs)
	}
	// Buying it again, and buying a dated plan on top, never pushes it past the marker.
	if _, err := r.svc.Grant(ctx, 7, lp.ID, 1); err != nil {
		t.Fatal(err)
	}
	later := clock
	*later = (*clock).AddDate(40, 0, 0)
	t.Cleanup(func() { *clock = t0 })
	if !r.entitled(t, 7) {
		t.Fatal("a lifetime subscription expired")
	}
	// Refunding the lifetime grant removes it (there are no days to take back).
	if _, _, err := r.st.RefundPayment(ctx, p.ID, 1, *clock); err != nil {
		t.Fatal(err)
	}
	if r.entitled(t, 7) {
		t.Fatal("a refunded lifetime subscription stayed")
	}
}

func TestADatedPlanOnTopOfLifetimeStaysLifetime(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	lp, _ := r.st.CreatePlan(ctx, pay.Plan{Title: "Forever", PriceMinor: 90000, Currency: pay.IRT, DurationDays: 0, Active: true})
	// The same plan changed from 30 days to lifetime while held: renewing keeps forever.
	mp, _ := r.st.CreatePlan(ctx, pay.Plan{Title: "Month", PriceMinor: 5, Currency: pay.IRT, DurationDays: 30, Active: true})
	if _, err := r.svc.Grant(ctx, 7, mp.ID, 1); err != nil {
		t.Fatal(err)
	}
	mp.DurationDays = 0
	if _, err := r.st.UpdatePlan(ctx, mp); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Grant(ctx, 7, mp.ID, 1); err != nil {
		t.Fatal(err)
	}
	_ = lp
	subs, _ := r.st.UserSubscriptions(ctx, 7, *clock)
	if len(subs) != 1 || !pay.IsForever(subs[0].ExpiresAt) {
		t.Fatalf("%+v", subs)
	}
	// A dated renewal over a forever subscription must not overflow it.
	mp.DurationDays = 30
	if _, err := r.st.UpdatePlan(ctx, mp); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Grant(ctx, 7, mp.ID, 1); err != nil {
		t.Fatal(err)
	}
	subs, _ = r.st.UserSubscriptions(ctx, 7, *clock)
	if len(subs) != 1 || !pay.IsForever(subs[0].ExpiresAt) {
		t.Fatalf("a dated renewal broke a lifetime subscription: %+v", subs)
	}
}

func TestDurationAndUntilText(t *testing.T) {
	if payment.Duration(0) != payment.LifetimeText || !strings.Contains(payment.Duration(30), "30") {
		t.Fatalf("%q %q", payment.Duration(0), payment.Duration(30))
	}
	if payment.Until(pay.Forever) != payment.LifetimeText || payment.Until(t0) == payment.LifetimeText {
		t.Fatal("Until")
	}
}
