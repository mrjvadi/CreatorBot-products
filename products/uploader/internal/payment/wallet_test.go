package payment_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func TestATopupIsConfirmedByAnAdminAndCreditsTheWalletOnce(t *testing.T) {
	r := newRig(t, true)
	r.enable(t, pay.Card)
	ctx := context.Background()
	b, err := r.svc.BeginTopup(ctx, 7, pay.IRT, 100_000, pay.Card)
	if err != nil {
		t.Fatal(err)
	}
	if b.Payment.Kind != pay.KindTopup || b.Card != testCard {
		t.Fatalf("%+v", b)
	}
	if _, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "FID", "UNIQ", "photo"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := r.svc.Confirm(ctx, b.Payment.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := r.st.WalletBalance(ctx, 7, pay.IRT); n != 100_000 {
		t.Fatalf("balance = %d", n)
	}
	if r.note.to(7) != 1 {
		t.Fatalf("the buyer is told once, got %d", r.note.to(7))
	}
	last := r.note.list[len(r.note.list)-1]
	if !strings.Contains(last.text, "حساب شما شارژ شد") || last.kb == nil || last.kb.InlineKeyboard[0][0].CallbackData != "wl:h" {
		t.Fatalf("notice: %+v", last)
	}
}

func TestTopupAmountsStayInsideTheLimits(t *testing.T) {
	r := newRig(t, true)
	r.enable(t, pay.Card)
	ctx := context.Background()
	for _, n := range []int64{9_999, 100_000_001} {
		if _, err := r.svc.BeginTopup(ctx, 7, pay.IRT, n, pay.Card); !errors.Is(err, pay.ErrInvalid) {
			t.Fatalf("%d: %v", n, err)
		}
	}
	if err := r.svc.SaveWalletSettings(ctx, payment.WalletPatch{Limits: map[pay.Currency]payment.TopupLimits{
		pay.IRT: {Min: 1_000, Max: 5_000, Presets: []int64{1_000, 2_000}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.BeginTopup(ctx, 7, pay.IRT, 5_000, pay.Card); err != nil {
		t.Fatalf("inside the new limits: %v", err)
	}
	if _, err := r.svc.BeginTopup(ctx, 7, pay.IRT, 5_001, pay.Card); !errors.Is(err, pay.ErrInvalid) {
		t.Fatalf("above the new max: %v", err)
	}
	// Bad settings are refused as a whole.
	for _, bad := range []payment.TopupLimits{{Min: 0, Max: 10}, {Min: 10, Max: 5}, {Min: 1, Max: 10, Presets: []int64{11}}} {
		if err := r.svc.SaveWalletSettings(ctx, payment.WalletPatch{Limits: map[pay.Currency]payment.TopupLimits{pay.IRT: bad}}); !errors.Is(err, pay.ErrInvalid) {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
	off := false
	_ = r.svc.SaveWalletSettings(ctx, payment.WalletPatch{TopupOn: &off})
	if _, err := r.svc.BeginTopup(ctx, 7, pay.IRT, 2_000, pay.Card); !errors.Is(err, pay.ErrInvalid) {
		t.Fatalf("switched off: %v", err)
	}
	if cs, _ := r.svc.TopupCurrencies(ctx); len(cs) != 0 {
		t.Fatalf("currencies while off: %v", cs)
	}
}

func TestAShortBalanceSaysHowMuchIsMissingAndChangesNothing(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	_, _, _ = r.st.AdjustWallet(ctx, 7, pay.IRT, 20_000, 1, "start")
	_, err := r.svc.PayFromWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindPlan, PlanID: r.plan.ID})
	var short *payment.ErrInsufficientFunds
	if !errors.As(err, &short) || short.Short != 30_000 {
		t.Fatalf("%v", err)
	}
	if n, _ := r.st.WalletBalance(ctx, 7, pay.IRT); n != 20_000 {
		t.Fatalf("balance = %d", n)
	}
	_, _, _ = r.st.AdjustWallet(ctx, 7, pay.IRT, 30_000, 1, "more")
	rc, err := r.svc.PayFromWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindPlan, PlanID: r.plan.ID})
	if err != nil || rc.Balance != 0 || rc.Amount != 50_000 {
		t.Fatalf("%+v %v", rc, err)
	}
	if !r.entitled(t, 7) {
		t.Fatal("paid and not granted")
	}
}

func TestRefundToWalletReturnsTheMoneyAndTellsTheBuyer(t *testing.T) {
	r := newRig(t, true)
	r.enable(t, pay.Card)
	ctx := context.Background()
	b, err := r.svc.Begin(ctx, 7, r.plan.ID, pay.Card, "")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "FID", "UNIQ2", "photo")
	_, _, _ = r.svc.Confirm(ctx, b.Payment.ID, 1)
	if _, ch, err := r.svc.RefundToWallet(ctx, b.Payment.ID, 1); err != nil || !ch {
		t.Fatalf("%v %v", ch, err)
	}
	if n, _ := r.st.WalletBalance(ctx, 7, pay.IRT); n != 50_000 {
		t.Fatalf("balance = %d", n)
	}
	if r.entitled(t, 7) {
		t.Fatal("still entitled after the refund")
	}
	if _, ch, _ := r.svc.RefundToWallet(ctx, b.Payment.ID, 1); ch {
		t.Fatal("a second refund must be a no-op")
	}
	last := r.note.list[len(r.note.list)-1]
	if !strings.Contains(last.text, "به حساب شما برگشت") {
		t.Fatalf("notice: %q", last.text)
	}
}
