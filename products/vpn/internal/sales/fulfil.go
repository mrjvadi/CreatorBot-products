package sales

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Complete does the work of a paid order and tells the customer: it
// fulfils, then delivers; or, when the panel could not do it, refunds the
// full price to the wallet (V3) and tells the customer and the admins. Safe
// to call again for the same order, whatever happened before.
func (s *Sales) Complete(ctx context.Context, orderID int64) (Outcome, error) {
	// one run per order: a second one would delete the account the first is
	// still making and refund it. It reads the order again once it has the lock.
	defer s.runs.lock(orderID)()
	out, err := s.fulfil(ctx, orderID)
	if errors.Is(err, panel.ErrOutgoing) {
		return s.wait(ctx, orderID, err)
	}
	if err == nil {
		s.stopWaiting(ctx, out.Order)
		if out.Changed {
			s.note.Delivered(ctx, out)
		}
		return out, nil
	}
	var pf *panelFailure
	if !errors.As(err, &pf) {
		return Outcome{}, err // a database problem: the order stays paid and Recover retries
	}
	o, rerr := s.st.Order(ctx, orderID)
	if rerr != nil {
		return Outcome{}, rerr
	}
	_, _ = s.st.UpdateOrderDetail(ctx, orderID, func(d *store.OrderDetail) { d.FailReason = pf.class })
	changed, bal, rerr := s.st.RefundOrder(ctx, orderID, "panel: "+pf.class)
	if rerr != nil {
		s.log.Error("refund after a panel failure failed", "order", orderID, "err", rerr)
		s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
			return lang.T(ctx, "admin.refund_failed", kitlang.V{"order": strconv.FormatInt(orderID, 10),
				"user": strconv.FormatInt(o.UserID, 10)})
		})
		return Outcome{}, rerr
	}
	if changed {
		to := s.note.Speaking(ctx, o.UserID)
		s.note.Tell(to, o.UserID, moneyNote(to, "wallet.refunded", o.Amount, o.Currency, bal))
		s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
			return lang.T(ctx, "admin.refunded", kitlang.V{"order": strconv.FormatInt(o.ID, 10),
				"user": strconv.FormatInt(o.UserID, 10), "what": orderWhat(ctx, o.Kind), "reason": pf.class})
		})
	}
	return Outcome{Order: o}, fmt.Errorf("sales: order %d: %w: %w", orderID, ErrRefunded, pf.err)
}

// panelFailure is a failure of the panel, as opposed to our own database: the
// only kind that refunds.
type panelFailure struct {
	class string
	err   error
}

func (e *panelFailure) Error() string { return "panel failed (" + e.class + "): " + e.err.Error() }
func (e *panelFailure) Unwrap() error { return e.err }

func failed(err error) error {
	if errors.Is(err, panel.ErrOutgoing) {
		return err
	}
	return &panelFailure{class: failClass(err), err: err}
}

// Fulfil makes the thing the paid order bought exist. Idempotent: for an order
// already fulfilled it returns the result with Changed false.
func (s *Sales) fulfil(ctx context.Context, orderID int64) (Outcome, error) {
	o, err := s.st.Order(ctx, orderID)
	if err != nil {
		return Outcome{}, err
	}
	switch o.Status {
	case store.OrderFulfilled:
		v, err := s.st.Service(ctx, o.ServiceID)
		return Outcome{Order: o, Service: v}, err
	case store.OrderPaid:
		// an order being tried goes to the back of Recover's line
		if err := s.st.TouchPaidOrder(ctx, o.ID); err != nil {
			return Outcome{}, err
		}
	default:
		return Outcome{}, fmt.Errorf("%w: the order is %s, not paid", store.ErrConflict, o.Status)
	}
	switch o.Kind {
	case store.KindBuy:
		return s.fulfilBuy(ctx, o)
	case store.KindRenew, store.KindExtraVolume, store.KindExtraDays:
		return s.fulfilChange(ctx, o)
	case store.KindMove:
		return s.fulfilMove(ctx, o)
	}
	return Outcome{}, fmt.Errorf("%w: nothing to fulfil for a %s order", store.ErrInvalid, o.Kind)
}

// Links reads the live links of a service the user owns.
func (s *Sales) Links(ctx context.Context, user, serviceID int64) (Outcome, error) {
	v, err := s.own(ctx, user, serviceID)
	if err != nil {
		return Outcome{}, err
	}
	pn, err := s.st.Panel(ctx, v.PanelID)
	if err != nil {
		return Outcome{}, err
	}
	out := Outcome{Service: v, SubURL: v.SubURL}
	// A panel that cannot answer right now leaves the stored link: the
	// customer still gets something to use.
	if u, ok := s.liveAccount(ctx, pn, v.Username); ok {
		out.Links, out.SubURL = u.Links, firstNonEmpty(u.SubURL, v.SubURL)
	}
	return out, nil
}

// liveAccount reads the account from its panel; false when that is not possible now.
func (s *Sales) liveAccount(ctx context.Context, pn store.Panel, username string) (*panel.User, bool) {
	drv, err := s.open(ctx, pn)
	if err != nil {
		return nil, false
	}
	u, err := drv.GetUser(ctx, username)
	return u, err == nil
}

// Recover finishes the orders that were paid but not done (a crash between
// the money and the account): each is completed or refunded.
func (s *Sales) Recover(ctx context.Context, olderThan time.Duration) int {
	list, err := s.st.PaidOrders(ctx, olderThan, 50)
	if err != nil {
		s.log.Warn("list paid orders", "err", err)
		return 0
	}
	n := 0
	for _, o := range list {
		if _, err := s.Complete(ctx, o.ID); err != nil {
			s.log.Warn("recover order", "order", o.ID, "err", err)
			continue
		}
		n++
	}
	return n
}

// orderWhat is what an admin reads an order was for.
func orderWhat(ctx context.Context, kind string) string {
	switch kind {
	case store.KindBuy, store.KindRenew, store.KindExtraVolume, store.KindExtraDays, store.KindMove, store.KindTopup:
		return lang.T(ctx, "admin.what."+kind)
	}
	return kind
}
