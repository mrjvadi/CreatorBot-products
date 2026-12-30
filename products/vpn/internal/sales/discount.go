package sales

import (
	"context"
	"time"

	"github.com/mrjvadi/products/vpn/internal/store"
)

// DiscountHold is how long an unpaid order keeps a code's use.
const DiscountHold = 2 * time.Hour

// ApplyCode replaces the customer's pending order by one carrying the code;
// see store.DiscountOrder. The store's ErrCode… errors say why a code is
// refused; after too many refusals it answers store.ErrCodeTooMany without
// looking at the code.
func (s *Sales) ApplyCode(ctx context.Context, orderID, user int64, code string) (store.Order, error) {
	var o store.Order
	err := s.st.Try(ctx, user, s.now(), func() error {
		var err error
		o, err = s.st.DiscountOrder(ctx, orderID, user, code, s.now())
		return err
	})
	return o, err
}

// CodeOffered reports whether the order can still take a code and there is one
// to enter.
func (s *Sales) CodeOffered(ctx context.Context, o store.Order) (bool, error) {
	if (o.Kind != store.KindBuy && o.Kind != store.KindRenew) || o.DiscountCode != "" || o.Amount <= 0 {
		return false, nil
	}
	return s.st.HasLiveDiscount(ctx, s.now())
}
