package payment_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/payhttp"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
)

const (
	tonA = "UQAaaaaaaaaaaaaaaaaaaaaaaaaaaaaa1"
	tonB = "UQBbbbbbbbbbbbbbbbbbbbbbbbbbbbbb2"
	tonC = "UQCcccccccccccccccccccccccccccccc3"
)

// panelMethod is the owner saving a method on the payment pages.
func (r *rig) panelMethod(t *testing.T, kind string, enabled bool, values map[string]string, clear ...string) {
	t.Helper()
	ctx := context.Background()
	m, err := r.svc.Engine().Method(ctx, kind)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.Engine().SaveMethod(ctx, payments.MethodInput{Kind: kind, Label: m.Label, Enabled: enabled,
		Values: values, Clear: clear, Version: m.Version}); err != nil {
		t.Fatal(err)
	}
	r.svc.PanelChanged(ctx, 1, payhttp.Change{Action: payhttp.ChangedMethod, Kind: kind})
}

func (r *rig) wantTON(t *testing.T, when, address, on string) {
	t.Helper()
	got := r.oldRows(t, payment.KeyTONAddr, "pay.on.ton")
	if got[0] != address || got[1] != on {
		t.Fatalf("%s: rows %q, want %q %q", when, got, address, on)
	}
}

func (r *rig) engineValue(t *testing.T, kind, field string) string {
	t.Helper()
	m, err := r.svc.Engine().Method(context.Background(), kind)
	if err != nil {
		t.Fatal(err)
	}
	return m.Values[field]
}

func TestAWalletAddressIsMirroredBothWays(t *testing.T) {
	r := newRig(t, false)
	address := func() string { return r.engineValue(t, payments.KindTON, payments.FieldAddress) }
	r.oldWrites(t, map[string]string{"pay.on.ton": "1", payment.KeyTONAddr: tonA})
	r.takeOver(t)
	r.wantTON(t, "first upgrade", tonA, "1")

	// new: replaced on the panel, so the earlier version shows the new one
	r.panelMethod(t, payments.KindTON, true, map[string]string{payments.FieldAddress: tonB})
	r.wantTON(t, "replaced", tonB, "1")
	r.panelMethod(t, payments.KindTON, false, nil)
	r.wantTON(t, "switched off", tonB, "0")

	// old: replaces it and switches it on; new takes that once
	r.oldWrites(t, map[string]string{payment.KeyTONAddr: tonC, "pay.on.ton": "1"})
	r.takeOver(t)
	if address() != tonC || !r.methodOn(t, payments.KindTON) {
		t.Fatal(address())
	}
	r.panelMethod(t, payments.KindTON, true, map[string]string{payments.FieldAddress: tonA})
	r.takeOver(t)
	r.wantTON(t, "old, new, old, new", tonA, "1")
	if address() != tonA {
		t.Fatal("an old change came back", address())
	}

	// an address that cannot be one, then none at all
	r.oldWrites(t, map[string]string{payment.KeyTONAddr: "call me"})
	r.takeOver(t)
	if r.methodOn(t, payments.KindTON) || address() != "" {
		t.Fatal("still paying to the replaced address", address())
	}
	r.wantTON(t, "unusable", "", "0")
	r.oldWrites(t, map[string]string{payment.KeyTONAddr: tonB, "pay.on.ton": "1"})
	r.takeOver(t)
	r.oldWrites(t, map[string]string{payment.KeyTONAddr: ""})
	r.takeOver(t)
	if r.methodOn(t, payments.KindTON) || address() != "" {
		t.Fatal("removed there, kept here", address())
	}
}

func TestAMerchantKeyIsMirroredBothWays(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	box, _ := secretbox.New(keyHex)
	oldPut := func(v string) {
		if err := r.st.PutGatewaySecret(ctx, box, "zibal", v); err != nil {
			t.Fatal(err)
		}
	}
	oldKey := func() string {
		v, _ := r.st.GatewaySecret(ctx, box, "zibal")
		return v
	}
	newKey := func() string {
		v, err := r.svc.Engine().Secret(ctx, "zibal", "merchant")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	oldPut("KEY-ONE")
	r.oldWrites(t, map[string]string{"pay.on.zibal": "1"})
	r.takeOver(t)

	r.panelMethod(t, "zibal", true, map[string]string{"merchant": "KEY-TWO"})
	if oldKey() != "KEY-TWO" {
		t.Fatal("the earlier version keeps the replaced key", oldKey())
	}
	oldPut("KEY-THREE")
	r.takeOver(t)
	if newKey() != "KEY-THREE" {
		t.Fatal(newKey())
	}
	r.panelMethod(t, "zibal", false, nil, "merchant")
	if oldKey() != "" {
		t.Fatal("removed here, kept there", oldKey())
	}
	r.takeOver(t)
	if newKey() != "" || oldKey() != "" {
		t.Fatal("came back", newKey(), oldKey())
	}
	oldPut("KEY-FOUR")
	r.takeOver(t)
	if newKey() != "KEY-FOUR" {
		t.Fatal(newKey())
	}
	if err := r.st.DeleteGatewaySecret(ctx, "zibal"); err != nil {
		t.Fatal(err)
	}
	r.takeOver(t)
	if newKey() != "" || r.methodOn(t, "zibal") {
		t.Fatal("removed there, kept here", newKey())
	}
	// typed in the chat: both sides at once
	if err := r.svc.SetSecret(ctx, pay.Zibal, "KEY-FIVE"); err != nil {
		t.Fatal(err)
	}
	r.takeOver(t)
	if newKey() != "KEY-FIVE" || oldKey() != "KEY-FIVE" {
		t.Fatal(newKey(), oldKey())
	}
}

// The payer paid on the page but never pressed «I paid», and an earlier version
// closed the attempt after a rollback: the engine still asks.
func TestAPageGivenUpByAnEarlierVersionIsStillAskedAbout(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	if err := r.svc.SetSecret(ctx, pay.Zibal, secretValue); err != nil {
		t.Fatal(err)
	}
	r.enable(t, pay.Zibal)
	b := r.discounted(t, 7, r.plan.ID, pay.Zibal)
	*clock = time.Now().Add(25 * time.Hour)
	t.Cleanup(func() { *clock = t0 })
	r.zibal.mu.Lock()
	r.zibal.paid = true
	r.zibal.mu.Unlock()
	// the earlier version's expiry
	if _, err := r.sql(t, "update payments set status = 'failed' where id = $1", b.Payment.ID); err != nil {
		t.Fatal(err)
	}
	r.takeOver(t)
	r.svc.Engine().Tick(ctx)
	p, err := r.st.Payment(ctx, b.Payment.ID)
	if err != nil || p.Status != pay.Confirmed || !r.entitled(t, 7) {
		t.Fatalf("paid and never asked: %+v %v", p, err)
	}
}
