package webapp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestAWalletAddressPaymentOverTheAPI(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	const address = "UQBx3k9fQzAbcdefghijklmnopqrstuvwxyzABCDEF012345"
	_, err := r.s.Engine().SaveMethod(ctx, payments.MethodInput{Kind: payments.KindTON, Enabled: true,
		Values: map[string]string{payments.FieldAddress: address}})
	must(t, err)
	gb := 5
	prod, err := r.st.CreateProduct(ctx, store.ProductInput{Title: "ton", VolumeGB: &gb, Days: 30, PriceMinor: 2_000_000_000,
		Currency: "TON", Visible: true, LocationIDs: []int{r.loc.ID}})
	must(t, err)
	got := r.as(alice, "POST", "orders", map[string]any{"key": "ton-key-1", "kind": "buy", "location_id": r.loc.ID, "product_id": prod.ID})
	r.expect(got, 200, "")
	o := id(t, got.body["order"])
	pay := r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", o), map[string]string{"method_id": "ton"})
	r.expect(pay, 200, "")
	to, _ := pay.body["address"].(map[string]any)
	if pay.body["type"] != "address" || to["address"] != address {
		t.Fatal(pay.raw)
	}
	payment := int64(to["payment_id"].(float64))
	path := fmt.Sprintf("payments/%d/hash", payment)
	r.expect(r.as(alice, "POST", path, map[string]string{"hash": "nothing"}), 422, "bad_hash")
	r.expect(r.as(int64(8), "POST", path, map[string]string{"hash": strings.Repeat("cd", 32)}), 404, "not_found")
	r.expect(r.as(int64(8), "POST", fmt.Sprintf("payments/%d/check", payment), nil), 404, "not_found")
	sent := r.as(alice, "POST", path, map[string]string{"hash": strings.Repeat("ab", 32)})
	r.expect(sent, 200, "")
	if !strings.Contains(sent.raw, `"has_receipt":true`) || !strings.Contains(sent.raw, `"method":"ton"`) {
		t.Fatal(sent.raw)
	}
}
