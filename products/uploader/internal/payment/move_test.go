package payment_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

func TestAnUpgradeKeepsMethodsCardsKeysAndHistory(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	l := r.legacyData(t)
	before := r.expiry(t, 11)
	r.takeOver(t)
	r.takeOver(t) // every start runs it

	on, ready, err := r.svc.Ready(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for m, want := range map[pay.Method]bool{pay.Card: true, pay.Zibal: true, pay.TONWal: false, pay.TRONWal: false, pay.Stars: false, pay.Zarinpal: false} {
		if on[m] != want {
			t.Errorf("%s on=%v want %v", m, on[m], want)
		}
	}
	if !ready[pay.Card] || !ready[pay.Zibal] {
		t.Fatalf("ready: %v", ready)
	}
	st, _ := r.svc.Settings(ctx)
	if st.CardNumber != oddCard || st.CardHolder != "Holder" {
		t.Fatalf("card: %+v", st)
	}
	if !r.svc.Switched(ctx, payments.FeatureOnline) || r.svc.Switched(ctx, payments.FeatureSMS) || r.svc.Switched(ctx, payments.FeatureAuto) {
		t.Fatal("only the gateways' switch comes on")
	}
	for id, want := range map[int64]payments.State{l.paid.ID: payments.Paid, l.review.ID: payments.Review,
		l.open.ID: payments.Open, l.rejected.ID: payments.Rejected, l.gateway.ID: payments.Open} {
		if got := r.state(t, id); got != want {
			t.Errorf("payment %d: %s want %s", id, got, want)
		}
	}
	if r.expiry(t, 11) != before || len(r.note.list) != 0 {
		t.Fatalf("an earlier paid payment was delivered again: %s -> %s, notes %d", before, r.expiry(t, 11), len(r.note.list))
	}
	if _, changed, err := r.svc.Confirm(ctx, l.review.ID, 1); err != nil || !changed || !r.entitled(t, 12) {
		t.Fatalf("approve an earlier receipt: %v %v", changed, err)
	}
	r.zibal.paid, r.zibal.reqAmt = true, 500000
	if out, err := r.svc.Verify(ctx, l.gateway.ID, 15); err != nil || !out.Paid || !r.entitled(t, 15) {
		t.Fatalf("an earlier gateway attempt: %+v %v", out, err)
	}
}

func TestPaidDeliveredAgainAndAtOnceTellsOnce(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	r.enable(t, pay.Card)
	b, err := r.svc.Begin(ctx, 7, r.plan.ID, pay.Card, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "F", "U", "photo"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.svc.Confirm(ctx, b.Payment.ID, 1); err != nil {
		t.Fatal(err)
	}
	p, err := r.svc.Engine().Payment(ctx, b.Payment.ID)
	if err != nil {
		t.Fatal(err)
	}
	before := r.expiry(t, 7)
	together(8, func() { r.svc.Redeliver(ctx, p) })
	if r.note.to(7) != 1 || r.expiry(t, 7) != before {
		t.Fatalf("notes %d, expiry %s -> %s", r.note.to(7), before, r.expiry(t, 7))
	}
}

func TestApproveAndRejectAtOnceDecideOnce(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	r.enable(t, pay.Card)
	b, _ := r.svc.Begin(ctx, 7, r.plan.ID, pay.Card, "")
	if _, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "F", "U", "photo"); err != nil {
		t.Fatal(err)
	}
	var n, changed atomic.Int32
	together(8, func() {
		decide := r.svc.Confirm
		if n.Add(1)%2 == 0 {
			decide = r.svc.Reject
		}
		if _, ch, err := decide(ctx, b.Payment.ID, 1); err == nil && ch {
			changed.Add(1)
		}
	})
	paid := r.state(t, b.Payment.ID) == payments.Paid
	if changed.Load() != 1 || r.entitled(t, 7) != paid || r.note.to(7) != 1 {
		t.Fatalf("changed=%d paid=%v entitled=%v notes=%d", changed.Load(), paid, r.entitled(t, 7), r.note.to(7))
	}
}

func TestCallbackAndButtonAtOnceGrantOnce(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	if err := r.svc.SetSecret(ctx, pay.Zibal, secretValue); err != nil {
		t.Fatal(err)
	}
	r.enable(t, pay.Zibal)
	b, err := r.svc.Begin(ctx, 7, r.plan.ID, pay.Zibal, "")
	if err != nil {
		t.Fatal(err)
	}
	r.zibal.paid = true
	h := r.svc.PublicHandler()
	together(8, func() {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/pay/cb/"+itoa(b.Payment.ID), nil))
		_, _ = r.svc.Verify(ctx, b.Payment.ID, 7)
	})
	subs, _ := r.st.UserSubscriptions(ctx, 7, *clock)
	if len(subs) != 1 || !subs[0].ExpiresAt.Equal(clock.AddDate(0, 0, 30)) || r.note.to(7) != 1 {
		t.Fatalf("subs %+v notes %d", subs, r.note.to(7))
	}
}

func TestAnotherBotsPaymentIsNotThere(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	r.enable(t, pay.Card)
	b, _ := r.svc.Begin(ctx, 7, r.plan.ID, pay.Card, "")
	other, err := store.Open(ctx, appDSN(), "inst_other")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(other.Close)
	svc := payment.New(payment.Config{Store: other, Notifier: r.note, Now: r.now})
	if err := svc.TakeOver(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Confirm(ctx, b.Payment.ID, 1); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("confirm: %v", err)
	}
	if _, err := svc.SubmitReceipt(ctx, b.Payment.ID, 7, "F", "U", "photo"); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("receipt: %v", err)
	}
	if _, err := svc.Engine().Payment(ctx, b.Payment.ID); !errors.Is(err, payments.ErrNotFound) {
		t.Fatalf("read: %v", err)
	}
	if r.state(t, b.Payment.ID) != payments.Open {
		t.Fatal("moved")
	}
}

// The previous version reads and decides with its own queries, and what it did
// is taken up again by the next upgrade.
func TestARollbackReadsAndDecidesAndTheNextUpgradeFollows(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	if err := r.svc.SetSecret(ctx, pay.Zibal, secretValue); err != nil {
		t.Fatal(err)
	}
	r.enable(t, pay.Card, pay.Zibal)
	begin := func(user int64, m pay.Method) int64 {
		b, err := r.svc.Begin(ctx, user, r.plan.ID, m, "")
		if err != nil {
			t.Fatal(err)
		}
		return b.Payment.ID
	}
	card, gate, dropped := begin(21, pay.Card), begin(22, pay.Zibal), begin(23, pay.Card)
	if _, err := r.svc.SubmitReceipt(ctx, card, 21, "F", "U", "photo"); err != nil {
		t.Fatal(err)
	}
	row := func(id int64) string {
		out, err := r.sql(t, "select concat_ws('|', method, status, authority, coalesce(receipt_file_id,'')) from payments where id=$1", id)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := row(card); got != "card|pending||F" {
		t.Fatalf("card row %q", got)
	}
	if got := row(gate); got != "zibal|pending|555|" {
		t.Fatalf("gateway row %q", got)
	}
	// the old version at work
	if _, changed, err := storetest.ConfirmPayment(ctx, r.st, card, 1, "", *clock); err != nil || !changed {
		t.Fatalf("old confirm: %v %v", changed, err)
	}
	if _, _, err := storetest.FailPayment(ctx, r.st, dropped, *clock); err != nil {
		t.Fatal(err)
	}
	before := r.expiry(t, 21)
	r.takeOver(t)
	if r.state(t, card) != payments.Paid || r.state(t, dropped) != payments.Failed || r.state(t, gate) != payments.Open {
		t.Fatal(r.state(t, card), r.state(t, dropped), r.state(t, gate))
	}
	if _, changed, _ := r.svc.Confirm(ctx, card, 1); changed || r.expiry(t, 21) != before {
		t.Fatal("delivered a second time")
	}
}

func together(n int, f func()) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			f()
		}()
	}
	close(start)
	wg.Wait()
}
