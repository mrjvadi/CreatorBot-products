package payment_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/stars"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func TestGatewayVerifyConfirmsOnceAndNeverTrustsTheClient(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	if err := r.svc.SetSecret(ctx, pay.Zibal, secretValue); err != nil {
		t.Fatal(err)
	}
	r.enable(t, pay.Zibal)
	b, err := r.svc.Begin(ctx, 7, r.plan.ID, pay.Zibal, "mycode")
	if err != nil {
		t.Fatal(err)
	}
	if b.PayURL == "" || r.zibal.reqAmt != 500000 {
		t.Fatalf("url=%q rial=%d (toman must be sent as rial)", b.PayURL, r.zibal.reqAmt)
	}
	// Not paid: pending, nothing granted.
	out, err := r.svc.Verify(ctx, b.Payment.ID, 7)
	if err != nil || out.Paid || r.entitled(t, 7) {
		t.Fatalf("unpaid verify: %+v %v", out, err)
	}
	// Another user cannot verify it.
	if _, err := r.svc.Verify(ctx, b.Payment.ID, 99); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("foreign verify: %v", err)
	}
	// The public callback with a forged "success" query while the gateway says
	// unpaid must grant nothing.
	h := r.svc.PublicHandler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/pay/cb/"+itoa(b.Payment.ID)+"?success=1&status=2&trackId=555&Status=OK", nil))
	if r.entitled(t, 7) {
		t.Fatal("a forged callback query granted access")
	}
	// Paid for real: first verify confirms, repeats do not re-credit or re-notify.
	r.zibal.paid = true
	*clock = clock.Add(3 * time.Second) // past the public callback throttle
	defer func() { *clock = t0 }()
	for i := 0; i < 3; i++ {
		out, err = r.svc.Verify(ctx, b.Payment.ID, 7)
		if err != nil || !out.Paid {
			t.Fatalf("paid verify %d: %+v %v", i, out, err)
		}
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/pay/cb/"+itoa(b.Payment.ID), nil))
	if rec.Code != 200 || !r.entitled(t, 7) {
		t.Fatalf("callback after payment: %d", rec.Code)
	}
	if n := r.note.to(7); n != 1 {
		t.Fatalf("user notified %d times, want 1", n)
	}
	subs, _ := r.st.UserSubscriptions(ctx, 7, t0)
	if len(subs) != 1 || !subs[0].ExpiresAt.Equal(t0.Add(3*time.Second).AddDate(0, 0, 30)) {
		t.Fatalf("credited more than once: %+v", subs)
	}
	last := r.note.list[len(r.note.list)-1]
	if last.kb == nil || last.kb.InlineKeyboard[0][0].CallbackData != "pay:g:mycode" {
		t.Fatalf("no 'get the file' button: %+v", last.kb)
	}
}

func TestGatewayAmountMismatchIsHeldAndGrantsNothing(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	_ = r.svc.SetSecret(ctx, pay.Zibal, secretValue)
	r.enable(t, pay.Zibal)
	b, err := r.svc.Begin(ctx, 7, r.plan.ID, pay.Zibal, "")
	if err != nil {
		t.Fatal(err)
	}
	r.zibal.paid, r.zibal.amount = true, 1000 // the gateway says a different amount was paid
	out, err := r.svc.Verify(ctx, b.Payment.ID, 7)
	// Money moved, so it waits for a person instead of reading as failed.
	if err != nil || out.Paid || out.Payment.Status != pay.Pending || r.entitled(t, 7) {
		t.Fatalf("mismatch: %+v %v", out, err)
	}
}

func TestNoKeyRefusesSecretsAndNothingLeaks(t *testing.T) {
	r := newRig(t, false)
	ctx := context.Background()
	if err := r.svc.SetSecret(ctx, pay.Zibal, secretValue); !errors.Is(err, store.ErrNoKey) {
		t.Fatalf("write without the host key: %v", err)
	}
	if set, _ := r.svc.SecretsSet(ctx); set["zibal"] {
		t.Fatal("a refused secret is stored")
	}
	r.enable(t, pay.Zibal)
	if _, err := r.svc.Begin(ctx, 7, r.plan.ID, pay.Zibal, ""); err == nil {
		t.Fatal("a gateway without a key was usable")
	}
	if strings.Contains(r.logs.String(), secretValue) {
		t.Fatal("a secret reached the log")
	}
}

func TestManualPaymentNeedsAReferenceAndConfirmsOnce(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	r.enable(t, pay.Card)
	b, err := r.svc.Begin(ctx, 7, r.plan.ID, pay.Card, "")
	if err != nil || b.Card != testCard {
		t.Fatalf("begin: %+v %v", b, err)
	}
	// An admin cannot confirm before there is a reference.
	if _, _, err := r.svc.Confirm(ctx, b.Payment.ID, 1); !errors.Is(err, pay.ErrInvalid) {
		t.Fatalf("confirm without reference: %v", err)
	}
	if _, err := r.svc.Submit(ctx, b.Payment.ID, 99, "REF12345"); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("someone else's payment: %v", err)
	}
	// Card-to-card is proved by a photo: typed text, even a plausible
	// reference, is refused and nothing reaches the admin.
	for _, text := range []string{"x", "REF12345"} {
		if _, err := r.svc.Submit(ctx, b.Payment.ID, 7, text); !errors.Is(err, payment.ErrReceiptRequired) || !errors.Is(err, pay.ErrInvalid) {
			t.Fatalf("a typed reference for a card payment: %v", err)
		}
	}
	if r.note.to(1) != 0 {
		t.Fatal("a rejected text reached the admin")
	}
	if _, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 99, "F1", "U1", "photo"); !errors.Is(err, payment.ErrNotFound) {
		t.Fatalf("someone else's receipt: %v", err)
	}
	if _, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "F1", "U1", "video"); !errors.Is(err, pay.ErrInvalid) {
		t.Fatalf("a receipt of an unknown kind: %v", err)
	}
	got, err := r.svc.SubmitReceipt(ctx, b.Payment.ID, 7, "F1", "U1", "photo")
	if err != nil {
		t.Fatal(err)
	}
	if got.ReceiptFileID != "F1" || got.ReceiptKind != "photo" {
		t.Fatalf("receipt not stored: %+v", got)
	}
	if r.note.to(1) != 1 {
		t.Fatalf("the owner was not told: %+v", r.note.list)
	}
	// A second payment with the same reference is refused.
	b2, _ := r.svc.Begin(ctx, 8, r.plan.ID, pay.Card, "")
	if _, err := r.svc.SubmitReceipt(ctx, b2.Payment.ID, 8, "F1-copy", "U1", "photo"); !errors.Is(err, payment.ErrDuplicateRef) {
		t.Fatalf("duplicate receipt photo: %v", err)
	}
	var wg sync.WaitGroup
	changed := 0
	var mu sync.Mutex
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, ch, err := r.svc.Confirm(ctx, b.Payment.ID, 1)
			if err != nil {
				t.Error(err)
			}
			if ch {
				mu.Lock()
				changed++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if changed != 1 || !r.entitled(t, 7) || r.entitled(t, 8) {
		t.Fatalf("changed=%d entitled7=%v entitled8=%v", changed, r.entitled(t, 7), r.entitled(t, 8))
	}
	if r.note.to(7) != 1 {
		t.Fatalf("user told %d times", r.note.to(7))
	}
	// A rejected payment cannot be confirmed afterwards.
	if _, _, err := r.svc.Reject(ctx, b2.Payment.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.svc.Confirm(ctx, b2.Payment.ID, 1); err == nil {
		t.Fatal("confirmed a rejected payment")
	}
}

func TestStarsFlow(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	xp, err := r.st.CreatePlan(ctx, pay.Plan{Title: "Stars", PriceMinor: 100, Currency: pay.XTR, DurationDays: 7, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	r.enable(t, pay.Stars)
	// A toman plan does not offer Stars.
	if ms, _ := r.svc.Methods(ctx, r.plan); len(ms) != 0 {
		t.Fatalf("stars offered for a toman plan: %v", ms)
	}
	b, err := r.svc.Begin(ctx, 7, xp.ID, pay.Stars, "")
	if err != nil || !b.InvoiceSent || len(r.stars.invoices) != 1 {
		t.Fatalf("begin: %+v %v", b, err)
	}
	payload := r.stars.invoices[0]
	r.svc.OnPreCheckout(ctx, stars.PreCheckout{ID: "q", FromID: 7, Currency: "XTR", TotalAmount: 100, Payload: payload})
	r.svc.OnPreCheckout(ctx, stars.PreCheckout{ID: "q", FromID: 7, Currency: "XTR", TotalAmount: 1, Payload: payload})
	r.svc.OnPreCheckout(ctx, stars.PreCheckout{ID: "q", FromID: 8, Currency: "XTR", TotalAmount: 100, Payload: payload})
	if got := r.stars.answers; len(got) != 3 || !got[0] || got[1] || got[2] {
		t.Fatalf("pre-checkout answers: %v", got)
	}
	r.svc.OnPaid(ctx, stars.Paid{FromID: 7, Currency: "XTR", TotalAmount: 100, Payload: payload, ChargeID: "CH-1"})
	r.svc.OnPaid(ctx, stars.Paid{FromID: 7, Currency: "XTR", TotalAmount: 100, Payload: payload, ChargeID: "CH-1"}) // redelivered update
	if !r.entitled(t, 7) || len(r.stars.refunds) != 0 || r.note.to(7) != 1 {
		t.Fatalf("entitled=%v refunds=%v notes=%d", r.entitled(t, 7), r.stars.refunds, r.note.to(7))
	}
	// A receipt that matches nothing is refunded.
	r.svc.OnPaid(ctx, stars.Paid{FromID: 9, Currency: "XTR", TotalAmount: 100, Payload: "pay:99999", ChargeID: "CH-2"})
	if len(r.stars.refunds) != 1 || r.stars.refunds[0] != "CH-2" || r.entitled(t, 9) {
		t.Fatalf("unmatched receipt: refunds=%v", r.stars.refunds)
	}
	// Refunding the real one revokes access.
	if _, ch, err := r.svc.Refund(ctx, b.Payment.ID, 1); err != nil || !ch || r.entitled(t, 7) {
		t.Fatalf("refund: %v %v", ch, err)
	}
	if got := r.stars.refunds; len(got) != 2 || got[1] != "CH-1" {
		t.Fatalf("refunds %v", got)
	}
}
