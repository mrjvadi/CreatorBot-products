package store_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/store"
)

// Telegram ids and row cursors do not fit 32 bits; the payment filters must
// take them.
func TestPaymentFiltersTakeIDsBeyond32Bits(t *testing.T) {
	const user = int64(7_000_000_001)
	ctx := context.Background()
	s := payStore(t, "inst_A")
	plan := mkPlan(t, s, 30)
	if _, err := s.GrantPlan(ctx, user, plan.ID, 1, at); err != nil {
		t.Fatal(err)
	}
	list, err := s.Payments(ctx, store.PaymentFilter{TelegramID: user, Before: 1 << 40})
	if err != nil || len(list) != 1 {
		t.Fatalf("payments: %d rows, err %v", len(list), err)
	}
}
