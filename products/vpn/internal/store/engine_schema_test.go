package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func engineState(t *testing.T, s *store.Store, payment int64) (state string) {
	t.Helper()
	if err := s.Pool().QueryRow(context.Background(), `select state from pay_details where payment_id = $1`, payment).Scan(&state); err != nil {
		t.Fatal(err)
	}
	return state
}

func TestTheEngineTablesAreInTheSchema(t *testing.T) {
	payments.AssertSchema(t, testdb.New(t).OwnerDSN)
}

func TestARefundedOrderIsRefundedForTheEngineToo(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if err := storetest.WireRefunds(s); err != nil {
		t.Fatal(err)
	}
	o := openBuy(t, s, 7, "a", 100)
	if _, _, err := s.AdjustWallet(ctx, 7, "IRT", 100, 1, "seed"); err != nil {
		t.Fatal(err)
	}
	p, left, err := storetest.PayWithWallet(ctx, s, o.ID, 7)
	if err != nil || left != 0 {
		t.Fatal(left, err)
	}
	if changed, balance, err := s.RefundOrder(ctx, o.ID, "panel"); err != nil || !changed || balance != 100 {
		t.Fatal(changed, balance, err)
	}
	if got := engineState(t, s, p.ID); got != "refunded" {
		t.Fatal("engine state", got)
	}
}

// The database itself refuses a gateway approval the engine did not make.
func TestAGatewayPaymentIsApprovedByTheEngineOnly(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	o := openBuy(t, s, 7, "a", 100)
	var id int64
	if err := s.Pool().QueryRow(ctx, `insert into payments (order_id, method, gateway_kind, amount_minor, currency)
		values ($1, 'gateway', 'zibal', 100, 'IRT') returning id`, o.ID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Pool().Exec(ctx, `update payments set status = 'approved' where id = $1`, id); err == nil {
		t.Fatal("approved without the engine")
	}
}

func TestAnOrderWithALiveGatewayPageIsNotExpired(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	code(t, s, store.Discount{Code: "HALF", Percent: 50})
	if _, _, err := s.EnsureUser(ctx, 7, ""); err != nil {
		t.Fatal(err)
	}
	o, err := s.DiscountOrder(ctx, openBuy(t, s, 7, "a", 100).ID, 7, "HALF", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := storetest.OpenPayment(ctx, s, o.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	page := func(until string) {
		if _, err := s.Pool().Exec(ctx, `update pay_details set provider_ref = 'page', ask_until = now() + $2::interval
			where payment_id = $1`, p.ID, until); err != nil {
			t.Fatal(err)
		}
	}
	page("1 hour")
	if n, err := s.ExpireDiscountOrders(ctx, 0); err != nil || n != 0 {
		t.Fatal("expired under a live page", n, err)
	}
	page("-1 hour")
	if n, err := s.ExpireDiscountOrders(ctx, 0); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
