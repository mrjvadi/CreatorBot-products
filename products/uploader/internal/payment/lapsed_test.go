package payment_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/stars"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// discounted turns codes on, creates OFF20 and opens a payment of the plan with
// it applied.
func (r *rig) discounted(t *testing.T, user int64, planID int64, m pay.Method) payment.Begun {
	t.Helper()
	ctx := context.Background()
	if err := r.st.SetSettings(ctx, map[string]string{store.SettingDiscountsOn: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.SaveDiscount(ctx, discount.Discount{Code: "OFF20", Percent: 20, MaxUses: 1, PerUser: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	plan, err := r.st.Plan(ctx, planID)
	if err != nil {
		t.Fatal(err)
	}
	subj := pay.PlanSubject(plan)
	if err := r.svc.ApplyCode(ctx, user, "plan", subj, "off20"); err != nil {
		t.Fatal(err)
	}
	q, err := r.svc.AppliedCode(ctx, user, "plan", subj)
	if err != nil {
		t.Fatal(err)
	}
	subj.DiscountID = q.ID
	b, err := r.svc.BeginSubject(ctx, user, subj, m, "")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// lapse lets the hold run out and closes it.
func (r *rig) lapse(t *testing.T, id int64, after time.Duration) {
	t.Helper()
	ctx := context.Background()
	*clock = time.Now().Add(after)
	t.Cleanup(func() { *clock = t0 })
	r.svc.ExpireHeld(ctx)
	p, err := r.st.Payment(ctx, id)
	if err != nil || p.Status != pay.Failed {
		t.Fatalf("not closed: %+v %v", p, err)
	}
}

func (r *rig) used(t *testing.T) int {
	t.Helper()
	list, err := r.st.Discounts(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatalf("codes: %+v %v", list, err)
	}
	return list[0].Used
}

func TestAReceiptSentAfterTheCodesTimeRanOutStillReachesTheAdmins(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	r.enable(t, pay.Card)
	b := r.discounted(t, 7, r.plan.ID, pay.Card)
	r.lapse(t, b.Payment.ID, 3*time.Hour)
	if r.used(t) != 0 {
		t.Fatal("the use was not given back")
	}
	p, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "file", "uniq", "photo")
	if err != nil {
		t.Fatalf("a late receipt was refused: %v", err)
	}
	if p.Status != pay.Pending || !p.CodeLapsed || p.AmountMinor != 40000 {
		t.Fatalf("not queued at the shown amount: %+v", p)
	}
	if n, _ := r.st.PendingCount(ctx); n != 1 {
		t.Fatalf("queue: %d", n)
	}
	admin := r.note.list[len(r.note.list)-1]
	if admin.chat != 1 || !strings.Contains(admin.text, "مهلت کد تخفیف <code>OFF20</code>") || !strings.Contains(admin.text, "40,000") {
		t.Fatalf("admin notice: %+v", admin)
	}
	if _, changed, err := r.svc.Confirm(ctx, p.ID, 1); err != nil || !changed || !r.entitled(t, 7) {
		t.Fatalf("confirm: %v %v", changed, err)
	}
	if r.used(t) != 1 {
		t.Fatal("the confirmed discount is not counted")
	}
}

func TestALateHashIsQueuedOnceAndOnlyForItsPayer(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	addr := "UQabcdefghijklmnopqrstuvwxyz012345"
	if err := r.svc.SaveSettings(ctx, payment.SettingsPatch{On: map[pay.Method]bool{pay.TONWal: true}, TONAddress: &addr}); err != nil {
		t.Fatal(err)
	}
	plan, err := r.st.CreatePlan(ctx, pay.Plan{Title: "Ton", PriceMinor: 1_000_000_000, Currency: pay.TON, DurationDays: 30, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	b := r.discounted(t, 7, plan.ID, pay.TONWal)
	r.lapse(t, b.Payment.ID, 3*time.Hour)
	hash := strings.Repeat("ab", 20)
	if _, err := r.svc.Submit(ctx, b.Payment.ID, 8, hash); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("another user: %v", err)
	}
	p, err := r.svc.Submit(ctx, b.Payment.ID, 7, hash)
	if err != nil || p.Status != pay.Pending || !p.CodeLapsed {
		t.Fatalf("%+v %v", p, err)
	}
	if _, _, err := r.svc.Reject(ctx, p.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Submit(ctx, p.ID, 7, hash); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("a rejected payment was reopened: %v", err)
	}
}

func TestAGatewayPaidAfterTheAttemptWasClosedIsGranted(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	if err := r.svc.SetSecret(ctx, pay.Zibal, secretValue); err != nil {
		t.Fatal(err)
	}
	r.enable(t, pay.Zibal)
	b := r.discounted(t, 7, r.plan.ID, pay.Zibal)
	r.lapse(t, b.Payment.ID, 25*time.Hour)
	out, err := r.svc.Verify(ctx, b.Payment.ID, 7)
	if err != nil || out.Paid || out.Payment.Status != pay.Failed {
		t.Fatalf("unpaid and closed: %+v %v", out, err)
	}
	r.zibal.paid = true
	out, err = r.svc.Verify(ctx, b.Payment.ID, 7)
	if err != nil || !out.Paid || !out.Payment.CodeLapsed || !r.entitled(t, 7) {
		t.Fatalf("paid after closing: %+v %v", out, err)
	}
	if r.used(t) != 1 || r.note.to(1) == 0 {
		t.Fatalf("uses %d, admin notices %d", r.used(t), r.note.to(1))
	}
}

func TestAStarsReceiptAfterTheAttemptWasClosedIsGrantedNotRefunded(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	plan, err := r.st.CreatePlan(ctx, pay.Plan{Title: "Stars", PriceMinor: 100, Currency: pay.XTR, DurationDays: 7, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	r.enable(t, pay.Stars)
	b := r.discounted(t, 7, plan.ID, pay.Stars)
	r.lapse(t, b.Payment.ID, 3*time.Hour)
	r.svc.OnPaid(ctx, stars.Paid{FromID: 7, Currency: "XTR", TotalAmount: 80, Payload: r.stars.invoices[0], ChargeID: "CH-L"})
	if !r.entitled(t, 7) || len(r.stars.refunds) != 0 || r.used(t) != 1 {
		t.Fatalf("entitled=%v refunds=%v", r.entitled(t, 7), r.stars.refunds)
	}
}
