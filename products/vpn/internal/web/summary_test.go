package web_test

import (
	"context"
	"strconv"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
)

// The dashboard's money: finished sales count (not wallet top-ups), and the
// wallet total is what customers hold.
func TestTheSummaryCountsFinishedSalesAndTheMoneyCustomersHold(t *testing.T) {
	r := withMoney(t)
	ctx := context.Background()
	r.customer(7, "ali")
	empty := r.ok(owner, "GET", "/api/summary", nil)
	for _, k := range []string{"sales_today", "sales_7d", "wallet_held"} {
		if m, ok := empty[k].(map[string]any); !ok || len(m) != 0 {
			t.Fatalf("%s on an empty shop = %#v, want {}", k, empty[k])
		}
	}

	// a top-up is approved: the money is held, not sold
	top := r.cardPayment(7, "t1", "IMG", "U1")
	r.ok(owner, "POST", "/api/payments/"+strconv.FormatInt(top.ID, 10)+"/approve", nil)

	// an extra-days order is paid by card, approved and fulfilled: a sale
	p, err := r.st.CreatePanel(ctx, store.PanelInput{Name: "p", Kind: "manual", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	svc, _, err := r.st.CreateService(ctx, store.NewService{UserID: 7, ProductTitle: "ماهانه", Currency: "IRT", PanelID: p.ID,
		Username: "vpn_abc123", Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	o, _, err := r.st.CreateOrder(ctx, store.NewOrder{User: 7, Kind: store.KindExtraDays, Key: "x1", Amount: 700, Currency: "IRT", ServiceID: svc.ID})
	if err != nil {
		t.Fatal(err)
	}
	pay, err := storetest.OpenPayment(ctx, r.st, o.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if pay, err = storetest.SubmitReceipt(ctx, r.st, pay.ID, 7, "IMG", "U2", "photo"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := storetest.Approve(ctx, r.st, pay.ID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.FulfillOrder(ctx, o.ID, svc.ID, store.ServiceChange{Status: "active"}); err != nil {
		t.Fatal(err)
	}

	s := r.ok(owner, "GET", "/api/summary", nil)
	for _, k := range []string{"sales_today", "sales_7d"} {
		if got := s[k].(map[string]any)["IRT"]; got != float64(700) {
			t.Fatalf("%s = %#v, want 700 (the top-up is not a sale)", k, s[k])
		}
	}
	if got := s["wallet_held"].(map[string]any)["IRT"]; got != float64(5000) {
		t.Fatalf("wallet_held = %#v, want 5000", s["wallet_held"])
	}
}
