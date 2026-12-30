package sales_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

var errNoExit = fmt.Errorf("dial: %w: %w", panel.ErrUnavailable, panel.ErrOutgoing)

func (r *rig) recoverNow() int {
	r.t.Helper()
	if _, err := r.st.Pool().Exec(context.Background(), `update orders set updated_at = now() - interval '2 hours'`); err != nil {
		r.t.Fatal(err)
	}
	return r.s.Recover(context.Background(), time.Minute)
}

func (r *rig) failPanels(err error) {
	for _, p := range r.panels {
		p.Fail(err)
	}
}

func TestAPaidOrderWaitsForAnOutgoingServerWithoutRefundOrSecondAccount(t *testing.T) {
	r := newRig(t, 2)
	r.fund(7, 1000)
	r.failPanels(errNoExit)
	out, err := r.buy(7, "k")
	if !errors.Is(err, sales.ErrWaiting) || errors.Is(err, sales.ErrRefunded) {
		t.Fatalf("err = %v", err)
	}
	for range 3 {
		if n := r.recoverNow(); n != 0 {
			t.Fatalf("recovered %d orders with no way out", n)
		}
	}
	o, err := r.st.Order(context.Background(), out.Order.ID)
	if err != nil || o.Status != store.OrderPaid || r.balance(7) != 0 || r.accounts() != 0 {
		t.Fatalf("order %+v err %v balance %d accounts %d", o.Status, err, r.balance(7), r.accounts())
	}
	if len(r.rec.users[7]) != 1 || len(r.rec.admins) != 1 {
		t.Fatalf("told the customer %d times and the admins %d times", len(r.rec.users[7]), len(r.rec.admins))
	}
	r.failPanels(nil)
	if n := r.recoverNow(); n != 1 || r.accounts() != 1 || r.rec.count() != 1 || r.balance(7) != 0 {
		t.Fatalf("n=%d accounts=%d delivered=%d balance=%d", n, r.accounts(), r.rec.count(), r.balance(7))
	}
	o, err = r.st.Order(context.Background(), o.ID)
	if err != nil || o.Status != store.OrderFulfilled || o.Detail.FailReason != "" {
		t.Fatalf("after recovery: %+v %v", o, err)
	}
}

func TestAPaidRenewalWaitsForAnOutgoingServer(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 2000)
	first, err := r.buy(7, "k")
	if err != nil {
		t.Fatal(err)
	}
	renew, err := r.s.StartRenew(ctx, 7, first.Service.ID, "r")
	if err != nil {
		t.Fatal(err)
	}
	r.failPanels(errNoExit)
	if _, err := r.s.PayWithWallet(ctx, renew.ID, 7); !errors.Is(err, sales.ErrWaiting) {
		t.Fatalf("err = %v", err)
	}
	if r.balance(7) != 0 {
		t.Fatalf("refunded: balance %d", r.balance(7))
	}
	r.failPanels(nil)
	if n := r.recoverNow(); n != 1 || r.accounts() != 1 || r.balance(7) != 0 {
		t.Fatalf("n=%d accounts=%d balance=%d", n, r.accounts(), r.balance(7))
	}
}
