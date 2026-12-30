package webapp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestBuyConnectAndWallet(t *testing.T) {
	r := newRig(t)
	r.fund(alice, 5000)
	catalog := r.as(alice, "GET", "catalog", nil)
	r.expect(catalog, 200, "")
	if !strings.Contains(catalog.raw, `"Monthly"`) {
		t.Fatalf("catalog: %s", catalog.raw)
	}
	o := r.order(alice, "flow-key-01")
	paid := r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", o), map[string]string{"method_id": "wallet"})
	r.expect(paid, 200, "")
	if paid.body["type"] != "done" || paid.body["result"] != "done" || r.balance(alice) != 4000 {
		t.Fatalf("pay: %s", paid.raw)
	}
	svc := id(t, r.as(alice, "GET", "services", nil).body["services"].([]any)[0])
	card := r.as(alice, "GET", fmt.Sprintf("services/%d", svc), nil)
	r.expect(card, 200, "")
	if actions := card.body["actions"].([]any); !slices.Contains(actions, any("connect")) {
		t.Fatalf("card: %s", card.raw)
	}
	connect := r.as(alice, "GET", fmt.Sprintf("services/%d/connect", svc), nil)
	r.expect(connect, 200, "")
	if connect.body["kind"] == "none" || connect.body["configs"] == nil || connect.body["apps"] == nil {
		t.Fatalf("connect: %s", connect.raw)
	}
	w := r.as(alice, "GET", "wallet", nil)
	r.expect(w, 200, "")
	if rows := w.body["rows"].([]any); len(rows) != 2 {
		t.Fatalf("wallet: %s", w.raw)
	}
}

func TestStarsAndTopup(t *testing.T) {
	r := newRig(t)
	r.set("stars_rate", "300")
	r.set("card_number", "6037990000000000")
	got := r.as(alice, "POST", "orders", map[string]any{"key": "topup-key-1", "kind": "topup", "amount": 3000})
	r.expect(got, 200, "")
	o := id(t, got.body["order"])
	if strings.Contains(got.raw, `"id":"wallet"`) {
		t.Fatalf("a top-up paid from the wallet: %s", got.raw)
	}
	pay := r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", o), map[string]string{"method_id": "stars"})
	r.expect(pay, 200, "")
	if pay.body["invoice_url"] != "https://t.me/$invoice" || len(r.tg.invoices) != 1 || !strings.HasPrefix(r.tg.invoices[0], "pay:") {
		t.Fatalf("stars: %s %v", pay.raw, r.tg.invoices)
	}
	r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", o), map[string]string{"method_id": "gateway"}), 422, "method_off")
	cancel := r.as(alice, "POST", fmt.Sprintf("orders/%d/cancel", o), nil)
	r.expect(cancel, 200, "")
}

func TestStaticFiles(t *testing.T) {
	r := newRig(t)
	for path, want := range map[string]int{"/app/": 200, "/app/open.html": 200, "/app/open.js": 200,
		"/app/assets/../../webapp.go": http.StatusMovedPermanently, "/app/nothing": 404} {
		w := httptest.NewRecorder()
		r.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != want {
			t.Errorf("%s: %d", path, w.Code)
		}
		if w.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s: no security headers", path)
		}
	}
}

func TestTheTrialIsGivenOnceThenNoLongerOffered(t *testing.T) {
	r := newRig(t)
	for k, v := range map[string]string{"trial_on": "1", "trial_mb": "500", "trial_hours": "6", "trial_per_user": "1"} {
		r.set(k, v)
	}
	if home := r.as(alice, "GET", "home", nil); home.body["trial"] != true {
		t.Fatalf("not offered: %s", home.raw)
	}
	got := r.as(alice, "POST", "trial", nil)
	r.expect(got, 200, "")
	svc := id(t, got.body["service"])
	card := r.as(alice, "GET", fmt.Sprintf("services/%d", svc), nil)
	if actions := card.body["actions"].([]any); len(actions) != 1 || actions[0] != "connect" {
		t.Fatalf("trial card: %s", card.raw)
	}
	if home := r.as(alice, "GET", "home", nil); home.body["trial"] != false {
		t.Fatalf("still offered: %s", home.raw)
	}
	r.expect(r.as(alice, "POST", "trial", nil), 422, "trial_used")
	if r.accounts() != 1 {
		t.Fatalf("accounts: %d", r.accounts())
	}
}

func TestADiscountCodeLowersThePrice(t *testing.T) {
	r := newRig(t)
	_, err := r.st.SaveDiscount(t.Context(), store.Discount{Code: "HALF", Percent: 50, Enabled: true})
	must(t, err)
	r.fund(alice, 5000)
	old := r.order(alice, "code-key-01")
	got := r.as(alice, "POST", fmt.Sprintf("orders/%d/code", old), map[string]string{"code": " half "})
	r.expect(got, 200, "")
	order := got.body["order"].(map[string]any)
	if order["amount"] != float64(500) || order["discount"] != float64(500) || order["discount_code"] != "HALF" {
		t.Fatalf("code: %s", got.raw)
	}
	next := id(t, order)
	r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", next), map[string]string{"method_id": "wallet"}), 200, "")
	if r.balance(alice) != 4500 {
		t.Fatalf("balance: %d", r.balance(alice))
	}
	if next != old {
		r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", old), map[string]string{"method_id": "wallet"}), 409, "closed")
	}
}
