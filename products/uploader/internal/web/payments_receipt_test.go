package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// The payment.Store methods added for receipts and tracked messages, on the
// in-memory fake (the real ones are tested against Postgres in internal/store).
func (f *payFake) SubmitReceipt(_ context.Context, id, user int64, fileID, unique, kind string) (store.Payment, error) {
	p := f.pays[id]
	p.ExternalRef, p.ReceiptFileID, p.ReceiptKind = "photo:"+unique, fileID, kind
	f.pays[id] = p
	return p, nil
}
func (f *payFake) RecordPaymentMessage(context.Context, int64, store.PaymentMessage) error {
	return nil
}
func (f *payFake) PaymentMessages(context.Context, int64) ([]store.PaymentMessage, error) {
	return nil, nil
}

// receiptFiles is the ReceiptSource: file_id -> bytes.
type receiptFiles struct {
	files map[string][]byte
	err   error
}

func (r receiptFiles) Download(_ context.Context, id string, max int64) ([]byte, error) {
	if r.err != nil {
		return nil, r.err
	}
	b, ok := r.files[id]
	if !ok {
		return nil, errors.New("no such file")
	}
	if int64(len(b)) > max {
		return nil, tgfiles.ErrTooLarge
	}
	return b, nil
}

// a 1x1 PNG
var tinyPNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89\x00\x00\x00\rIDATx\x9cc\xf8\xff\xff?\x00\x05\xfe\x02\xfe\xa7\x9a\xa0\xa0\x00\x00\x00\x00IEND\xaeB`\x82")

func receiptHarness(t *testing.T, src ReceiptSource) (*harness, *payFake) {
	t.Helper()
	h, pf, _ := newPayHarness(t, true)
	svc := payment.New(payment.Config{Store: pf, Now: func() time.Time { return h.now }})
	ext := map[string]any{ExtPayments: svc}
	if src != nil {
		ext[ExtReceipts] = src
	}
	var err error
	h.h, err = New(Options{Store: pf, Sponsor: h.sp, Key: h.h.key, Instance: instance, TokenFingerprint: "fp-current-token",
		Messenger: h.tg, Status: status.New(nil, "test", func() time.Time { return h.now }), Now: func() time.Time { return h.now }, Ext: ext})
	if err != nil {
		t.Fatal(err)
	}
	return h, pf
}

func TestReceiptRouteStreamsTheImageToUsersAdminsOnly(t *testing.T) {
	h, pf := receiptHarness(t, receiptFiles{files: map[string][]byte{"F1": tinyPNG, "BIG": make([]byte, maxReceiptBytes+1), "DOC": []byte("%PDF-1.4 secret")}})
	plan, _ := pf.CreatePlan(context.Background(), pay.Plan{Title: "m", PriceMinor: 5, Currency: pay.IRT, DurationDays: 3, Active: true})
	mk := func(file, kind string) int64 {
		p, _ := pf.CreatePayment(context.Background(), 7, plan.ID, pay.Card, "")
		_, _ = pf.SubmitReceipt(context.Background(), p.ID, 7, file, "U"+file, kind)
		return p.ID
	}
	id := mk("F1", "photo")
	path := "/api/payments/" + itoa64(id) + "/receipt"

	w := h.do(300, "GET", path, nil, nil)
	expect(t, w, http.StatusOK)
	if ct := w.Header().Get("Content-Type"); ct != "image/png" {
		t.Fatalf("content type %q", ct)
	}
	if w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("headers: %v", w.Header())
	}
	if w.Body.Len() != len(tinyPNG) {
		t.Fatalf("body %d bytes", w.Body.Len())
	}
	// not an admin of this bot / an admin without manage_users / no identity
	expect(t, h.do(999, "GET", path, nil, nil), http.StatusForbidden)
	expect(t, h.do(400, "GET", path, nil, nil), http.StatusForbidden)
	expect(t, h.do(0, "GET", path, nil, nil), http.StatusForbidden)
	// another instance's (unknown here) payment, and one with no receipt: 404
	expect(t, h.do(300, "GET", "/api/payments/9999/receipt", nil, nil), http.StatusNotFound)
	plain, _ := pf.CreatePayment(context.Background(), 7, plan.ID, pay.TONWal, "")
	expect(t, h.do(300, "GET", "/api/payments/"+itoa64(plain.ID)+"/receipt", nil, nil), http.StatusNotFound)
	// too large -> 413; a non-image is a download, never rendered
	expect(t, h.do(300, "GET", "/api/payments/"+itoa64(mk("BIG", "photo"))+"/receipt", nil, nil), http.StatusRequestEntityTooLarge)
	d := h.do(300, "GET", "/api/payments/"+itoa64(mk("DOC", "document"))+"/receipt", nil, nil)
	expect(t, d, http.StatusOK)
	if d.Header().Get("Content-Type") != "application/octet-stream" || !strings.HasPrefix(d.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("a non-image must be an attachment: %v", d.Header())
	}
}

func TestReceiptRouteWithoutSourceIsUnavailable(t *testing.T) {
	h, pf := receiptHarness(t, nil)
	plan, _ := pf.CreatePlan(context.Background(), pay.Plan{Title: "m", PriceMinor: 5, Currency: pay.IRT, DurationDays: 3, Active: true})
	p, _ := pf.CreatePayment(context.Background(), 7, plan.ID, pay.Card, "")
	_, _ = pf.SubmitReceipt(context.Background(), p.ID, 7, "F", "U", "photo")
	expect(t, h.do(300, "GET", "/api/payments/"+itoa64(p.ID)+"/receipt", nil, nil), http.StatusServiceUnavailable)
}

func TestLifetimePlanThroughTheAPI(t *testing.T) {
	h, _, _ := newPayHarness(t, true)
	var a, b subPlanView
	expect(t, h.do(400, "POST", "/api/plans", map[string]any{"title": "Forever", "price": "90000", "currency": "IRT", "lifetime": true, "active": true}, &a), http.StatusCreated)
	if a.DurationDays != 0 || !a.Lifetime {
		t.Fatalf("lifetime flag: %+v", a)
	}
	expect(t, h.do(400, "POST", "/api/plans", map[string]any{"title": "Zero", "price": "90000", "currency": "IRT", "duration_days": 0, "active": true}, &b), http.StatusCreated)
	if !b.Lifetime {
		t.Fatalf("0 days is a lifetime plan: %+v", b)
	}
	expect(t, h.do(400, "POST", "/api/plans", map[string]any{"title": "x", "price": "1", "currency": "IRT", "duration_days": 4000}, nil), http.StatusBadRequest)
	expect(t, h.do(400, "POST", "/api/plans", map[string]any{"title": "x", "price": "1", "currency": "IRT", "duration_days": -1}, nil), http.StatusBadRequest)
}

func TestSubscribersMarkALifetimeOne(t *testing.T) {
	h, pf, _ := newPayHarness(t, true)
	pf.subs = []store.Subscription{
		{TelegramID: 1, PlanID: 1, PlanTitle: "Forever", StartsAt: h.now, ExpiresAt: pay.Forever},
		{TelegramID: 2, PlanID: 2, PlanTitle: "Month", StartsAt: h.now, ExpiresAt: h.now.Add(24 * time.Hour)},
	}
	var out struct{ Subscribers []subscriberView }
	expect(t, h.do(300, "GET", "/api/subscribers?active=1", nil, &out), http.StatusOK)
	if !out.Subscribers[0].Lifetime || !out.Subscribers[0].Active || out.Subscribers[1].Lifetime {
		t.Fatalf("%+v", out.Subscribers)
	}
}
