package store_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

// Telegram ids and row cursors do not fit 32 bits; every list filter must
// take them.
func TestListFiltersTakeIDsBeyond32Bits(t *testing.T) {
	const user, before = int64(7_000_000_001), int64(1) << 40
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p, err := s.CreatePanel(ctx, input("a"))
	if err != nil {
		t.Fatal(err)
	}
	if err := seedService(t, s, p.ID, user, "vpn_big001"); err != nil {
		t.Fatal(err)
	}
	buyOrder(t, s, user, "big", 100)

	services, err := s.Services(ctx, store.ServiceFilter{User: user, Before: before})
	if err != nil || len(services) != 1 {
		t.Errorf("services: %d rows, err %v", len(services), err)
	}
	orders, err := s.Orders(ctx, store.OrderFilter{User: user, Before: before})
	if err != nil || len(orders) != 1 {
		t.Errorf("orders: %d rows, err %v", len(orders), err)
	}
	if _, err := s.Payments(ctx, store.PaymentFilter{User: user, Before: before}); err != nil {
		t.Errorf("payments: %v", err)
	}
}
