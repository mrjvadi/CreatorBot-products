package sales_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// oldCardPayment is an order with a receipt the way 0.7.0 left it: a payments
// row and nothing for the engine.
func (r *rig) oldCardPayment(key string) (store.Order, int64) {
	r.t.Helper()
	ctx := context.Background()
	o, err := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, key)
	if err != nil {
		r.t.Fatal(err)
	}
	var id int64
	if err := r.st.Pool().QueryRow(ctx, `insert into payments (order_id, method, amount_minor, currency, receipt_file_id, receipt_kind)
		values ($1, 'card', $2, $3, $4, 'photo') returning id`, o.ID, o.Amount, o.Currency, "file-"+key).Scan(&id); err != nil {
		r.t.Fatal(err)
	}
	return o, id
}

func (r *rig) state(payment int64) payments.State {
	r.t.Helper()
	p, err := r.s.Engine().Payment(context.Background(), payment)
	if err != nil {
		r.t.Fatal(err)
	}
	return p.State
}

func TestAnEarlierPaymentIsTakenOverAndDecided(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	r.set(map[string]string{settings.KeyCardNumber: "6037000000000000"})
	_, id := r.oldCardPayment("a")
	for range 2 { // a second start changes nothing
		if err := r.s.TakeOver(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := r.state(id); got != payments.Review {
		t.Fatal(got)
	}
	if _, changed, err := r.s.Approve(ctx, id, 1); err != nil || !changed {
		t.Fatal(changed, err)
	}
	if r.accounts() != 1 || r.state(id) != payments.Paid {
		t.Fatal(r.accounts(), r.state(id))
	}
}

// After a rollback the previous version decides a payment the engine knows.
func TestAPaymentDecidedByTheEarlierVersionIsNotDecidedAgain(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	r.set(map[string]string{settings.KeyCardNumber: "6037000000000000"})
	o, id := r.oldCardPayment("a")
	if err := r.s.TakeOver(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.Pool().Exec(ctx, `update payments set status = 'approved', decided_by = 1, decided_at = now()
		where id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.Pool().Exec(ctx, `update orders set status = 'fulfilled' where id = $1`, o.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.s.TakeOver(ctx); err != nil {
		t.Fatal(err)
	}
	if got := r.state(id); got != payments.Paid {
		t.Fatal(got)
	}
	if _, changed, err := r.s.Approve(ctx, id, 1); err != nil || changed {
		t.Fatal(changed, err)
	}
	if r.balance(7) != 0 || r.accounts() != 0 || len(r.rec.decided) != 0 {
		t.Fatal(r.balance(7), r.accounts(), r.rec.decided)
	}
}

// A Stars invoice sent before the upgrade is still paid after it.
func TestAnEarlierStarsInvoiceIsPaidAfterTheUpgrade(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	r.set(map[string]string{settings.KeyStarsRate: "250"})
	o, err := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "s")
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	if err := r.st.Pool().QueryRow(ctx, `insert into payments (order_id, method, amount_minor, currency, stars)
		values ($1, 'stars', $2, $3, 4) returning id`, o.ID, o.Amount, o.Currency).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := r.s.TakeOver(ctx); err != nil {
		t.Fatal(err)
	}
	payload := fmt.Sprintf("pay:%d", id)
	if !r.s.PreCheckout(ctx, 7, "XTR", 4, payload) {
		t.Fatal("pre-checkout refused")
	}
	r.s.StarsPaid(ctx, 7, "XTR", 4, payload, "CHARGE-1")
	if r.accounts() != 1 || r.state(id) != payments.Paid {
		t.Fatal(r.accounts(), r.state(id), r.rec.admins)
	}
}
