package sales

import (
	"context"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/pricing"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// ComposableAt reports whether a composed plan or a trial can be made at a
// visible location right now.
func (s *Sales) ComposableAt(ctx context.Context, locationID int) (bool, error) {
	l, err := s.st.Location(ctx, locationID)
	if err != nil || !l.Visible {
		return false, ignoreNotFound(err)
	}
	offers, err := s.st.Offers(ctx, locationID)
	return err == nil && len(pick(offers, want{automated: true})) > 0, err
}

// CustomPlan is what the owner offers, with its bounds; active is false when
// composed plans are not sold.
func (s *Sales) CustomPlan(ctx context.Context) (plan settings.Custom, active bool, err error) {
	cfg, err := s.settings(ctx)
	return cfg.Sales.Custom, cfg.Sales.Custom.Active(), err
}

// customPrice is the price of a composed plan now, from the settings alone.
func (s *Sales) customPrice(ctx context.Context, gb, days int) (int64, error) {
	plan, active, err := s.CustomPlan(ctx)
	switch {
	case err != nil:
		return 0, err
	case !active:
		return 0, ErrNotSold
	case !plan.Allows(gb, days):
		return 0, ErrAmount
	}
	return pricing.Custom(gb, days, plan.GBPrice, plan.DayPrice), nil
}

// StartCustom opens an order for a plan the customer composed. The caller
// only says what is wanted; price and limits come from the settings.
func (s *Sales) StartCustom(ctx context.Context, user int64, locationID, gb, days int, key string) (store.Order, error) {
	amount, err := s.customPrice(ctx, gb, days)
	if err != nil {
		return store.Order{}, err
	}
	ok, err := s.ComposableAt(ctx, locationID)
	if err != nil {
		return store.Order{}, err
	}
	if !ok {
		return store.Order{}, ErrNoStock
	}
	cur, err := s.PrimaryCurrency(ctx)
	if err != nil {
		return store.Order{}, err
	}
	o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindBuy, Key: idemKey("custom", user, key),
		Amount: amount, Currency: cur, Detail: store.OrderDetail{LocationID: locationID, CustomGB: gb, CustomDays: days}})
	return o, err
}

// CustomTitle names a composed plan.
func CustomTitle(ctx context.Context, gb, days int) string {
	p := lang.Printer(ctx)
	return p.T("value.custom_title", kitlang.V{"gb": p.Int(int64(gb)), "days": p.Int(int64(days))})
}

// composed is the plan of a custom order or service, shaped like a product.
func composed(ctx context.Context, gb, days int) store.Product {
	return store.Product{Title: CustomTitle(ctx, gb, days), VolumeGB: &gb, Days: days}
}

// planOf is what a buy or renew order delivers: its composed plan, or its product.
func (s *Sales) planOf(ctx context.Context, o store.Order) (store.Product, error) {
	if o.Detail.CustomGB > 0 {
		return composed(s.note.Speaking(ctx, o.UserID), o.Detail.CustomGB, o.Detail.CustomDays), nil
	}
	return s.st.Product(ctx, o.ProductID)
}

// startCustomRenew renews a composed service at today's price for its size.
func (s *Sales) startCustomRenew(ctx context.Context, v store.Service, key string) (store.Order, error) {
	amount, err := s.customPrice(ctx, v.CustomGB, v.CustomDays)
	if err != nil {
		return store.Order{}, ErrNotSold
	}
	o, _, err := s.st.CreateOrder(ctx, store.NewOrder{User: v.UserID, Kind: store.KindRenew, Key: idemKey("renew", v.UserID, key),
		Amount: amount, Currency: v.Currency, ServiceID: v.ID, Detail: store.OrderDetail{CustomGB: v.CustomGB, CustomDays: v.CustomDays}})
	return o, err
}
