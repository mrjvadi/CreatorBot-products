package sales_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
)

// Orders that keep waiting go to the back of the line, so they cannot keep the
// newer ones from being tried.
func TestAWaitingOrderDoesNotStayAtTheHeadOfRecovery(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	var ids []int64
	for _, key := range []string{"a", "b"} {
		r.fund(7, 1000)
		o, err := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := storetest.PayWithWallet(ctx, r.st, o.ID, 7); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, o.ID)
	}
	r.failPanels(panel.ErrOutgoing)
	head := func() int64 {
		list, err := r.st.PaidOrders(ctx, 0, 1)
		if err != nil || len(list) != 1 {
			t.Fatal(list, err)
		}
		return list[0].ID
	}
	for _, want := range []int64{ids[0], ids[1], ids[0]} {
		got := head()
		if got != want {
			t.Fatalf("head %d, want %d", got, want)
		}
		if _, err := r.s.Complete(ctx, got); err == nil {
			t.Fatal("delivered without an exit")
		}
	}
}
