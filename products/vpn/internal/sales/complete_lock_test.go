package sales_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
)

// slowFirst makes the first account slowly: it exists on the panel while the
// call has not answered yet. Every later create fails as a panel that is down.
type slowFirst struct {
	panel.Panel
	calls   *atomic.Int32
	made    chan struct{}
	release chan struct{}
}

func (p slowFirst) CreateUser(ctx context.Context, req panel.CreateRequest) (*panel.User, error) {
	if p.calls.Add(1) > 1 {
		return nil, fmt.Errorf("%w: down", panel.ErrUnavailable)
	}
	u, err := p.Panel.CreateUser(ctx, req)
	close(p.made)
	<-p.release
	return u, err
}

// Two runs of one paid order (the buyer's own and a recovery pass): the second
// must not delete the account the first is making and refund it.
func TestASecondRunWaitsForTheOneMakingTheAccount(t *testing.T) {
	r := newRig(t, 1)
	ctx := context.Background()
	calls, made, release := &atomic.Int32{}, make(chan struct{}), make(chan struct{})
	s, err := sales.New(sales.Options{Store: r.st, Notifier: r.rec, Now: r.clock,
		Open: func(_ context.Context, p store.Panel) (panel.Panel, error) {
			return slowFirst{Panel: r.panels[p.ID], calls: calls, made: made, release: release}, nil
		},
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	r.fund(7, 1000)
	o, err := s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "k")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := storetest.PayWithWallet(ctx, r.st, o.ID, 7); err != nil {
		t.Fatal(err)
	}
	first, second := make(chan error, 1), make(chan error, 1)
	go func() { _, err := s.Complete(ctx, o.ID); first <- err }()
	<-made
	go func() { _, err := s.Complete(ctx, o.ID); second <- err }()
	select { // long enough for a run that does not wait to fail and refund
	case err := <-second:
		second <- err
	case <-time.After(time.Second):
	}
	close(release)
	if err := <-first; err != nil {
		t.Error("first run:", err)
	}
	if err := <-second; err != nil {
		t.Error("second run:", err)
	}
	got, err := r.st.Order(ctx, o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != store.OrderFulfilled || r.accounts() != 1 || r.balance(7) != 0 {
		t.Fatalf("order %s, accounts %d, balance %d", got.Status, r.accounts(), r.balance(7))
	}
}
