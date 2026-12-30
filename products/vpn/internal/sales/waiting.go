package sales

import (
	"context"
	"fmt"
	"strconv"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// noExit is the fail reason of an order waiting for an outgoing server.
const noExit = "no_exit"

// wait leaves an order paid, neither delivered nor refunded, because its panel
// was never asked; the customer and the admins hear of it once.
func (s *Sales) wait(ctx context.Context, orderID int64, cause error) (Outcome, error) {
	o, err := s.st.Order(ctx, orderID)
	if err != nil {
		return Outcome{}, err
	}
	if o.Detail.FailReason != noExit {
		if o, err = s.st.UpdateOrderDetail(ctx, orderID, func(d *store.OrderDetail) { d.FailReason = noExit }); err != nil {
			return Outcome{}, err
		}
		to := s.note.Speaking(ctx, o.UserID)
		s.note.Tell(to, o.UserID, botcopy.Note{Key: "pay.waiting"})
		s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
			return lang.T(ctx, "admin.waiting", kitlang.V{"order": strconv.FormatInt(o.ID, 10),
				"user": strconv.FormatInt(o.UserID, 10), "what": orderWhat(ctx, o.Kind)})
		})
	}
	return Outcome{Order: o}, fmt.Errorf("sales: order %d: %w: %w", orderID, ErrWaiting, cause)
}

// stopWaiting forgets that a now delivered order had to wait.
func (s *Sales) stopWaiting(ctx context.Context, o store.Order) {
	if o.Detail.FailReason != noExit {
		return
	}
	if err := s.st.ClearFailReason(ctx, o.ID); err != nil {
		s.log.Warn("clearing a waiting order", "order", o.ID, "err", err)
	}
}
