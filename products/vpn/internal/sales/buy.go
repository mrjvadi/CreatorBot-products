package sales

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrjvadi/products/vpn/internal/naming"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func limitBytes(volumeGB *int) int64 {
	if volumeGB == nil {
		return 0
	}
	return int64(*volumeGB) * gib
}

func (s *Sales) fulfilBuy(ctx context.Context, o store.Order) (Outcome, error) {
	if out, done, err := s.adoptService(ctx, o); done || err != nil {
		return out, err
	}
	prod, err := s.planOf(ctx, o)
	if errors.Is(err, store.ErrNotFound) {
		return Outcome{}, &panelFailure{class: "product_gone", err: err}
	}
	if err != nil {
		return Outcome{}, err
	}
	if o, err = s.pickUsername(ctx, o, func(d *store.OrderDetail) *string { return &d.Username }); err != nil {
		return Outcome{}, err
	}
	w := want{location: o.Detail.LocationID, category: categoryOf(prod), automated: o.Detail.CustomGB > 0}
	cands, err := s.targetsFor(ctx, prod, w, o.Detail.PanelID)
	if err != nil {
		return Outcome{}, err
	}
	if len(cands) == 0 {
		return Outcome{}, &panelFailure{class: "no_panel", err: ErrNoStock}
	}
	var expires time.Time
	if prod.Days > 0 {
		expires = s.now().AddDate(0, 0, prod.Days)
	}
	req := panel.CreateRequest{Username: o.Detail.Username, DataLimit: limitBytes(prod.VolumeGB), ExpiresAt: expires}
	return s.buyOnFirst(ctx, o, prod, cands, req)
}

// buyOnFirst creates the account on the first candidate panel that takes it.
func (s *Sales) buyOnFirst(ctx context.Context, o store.Order, prod store.Product, cands []target, req panel.CreateRequest) (Outcome, error) {
	var lastErr error
	for _, t := range cands {
		p := t.Panel
		var err error
		if o, err = s.st.UpdateOrderDetail(ctx, o.ID, func(d *store.OrderDetail) { d.PanelID = p.ID }); err != nil {
			return Outcome{}, err
		}
		req.Inbounds = t.refs()
		acct, err := s.createOn(ctx, p, req)
		if errors.Is(err, panel.ErrOutgoing) {
			return Outcome{}, err
		}
		if err != nil {
			lastErr = err
			s.log.Warn("create account failed", "order", o.ID, "panel", p.ID, "class", failClass(err))
			// An account that may exist and cannot be removed now is found
			// again when the order is retried; refunding would leave it behind.
			if derr := s.discard(ctx, p, req.Username, err); errors.Is(derr, panel.ErrOutgoing) {
				return Outcome{}, derr
			}
			continue
		}
		return s.recordSale(ctx, o, prod, t, req, acct)
	}
	return Outcome{}, failed(lastErr)
}

// adoptService finishes a buy whose service was already written (a crash
// between writing it and closing the order). done is false when there is none.
func (s *Sales) adoptService(ctx context.Context, o store.Order) (out Outcome, done bool, err error) {
	v, err := s.st.ServiceByOrder(ctx, o.ID)
	if errors.Is(err, store.ErrNotFound) {
		return Outcome{}, false, nil
	}
	if err != nil {
		return Outcome{}, false, err
	}
	if err := s.st.MarkFulfilled(ctx, o.ID, v.ID); err != nil {
		return Outcome{}, false, err
	}
	o.Status, o.ServiceID = store.OrderFulfilled, v.ID
	return Outcome{Order: o, Service: v, Changed: true}, true, nil
}

// pickUsername gives the order its panel username once (field says which
// detail field holds it); an order that has one keeps it across retries.
func (s *Sales) pickUsername(ctx context.Context, o store.Order, field func(*store.OrderDetail) *string) (store.Order, error) {
	d := o.Detail
	if *field(&d) != "" {
		return o, nil
	}
	cfg, err := s.settings(ctx)
	if err != nil {
		return o, err
	}
	name := naming.Username(cfg.UsernamePattern, o.UserID, s.rnd)
	return s.st.UpdateOrderDetail(ctx, o.ID, func(d *store.OrderDetail) {
		if f := field(d); *f == "" {
			*f = name
		}
	})
}

// recordSale writes the service of a created account and closes the order.
func (s *Sales) recordSale(ctx context.Context, o store.Order, prod store.Product, t target, req panel.CreateRequest, acct *panel.User) (Outcome, error) {
	var exp *time.Time
	switch {
	case !acct.ExpiresAt.IsZero():
		exp = &acct.ExpiresAt
	case !req.ExpiresAt.IsZero():
		exp = &req.ExpiresAt
	}
	svc, _, err := s.st.CreateService(ctx, store.NewService{UserID: o.UserID, ProductID: prod.ID, ProductTitle: prod.Title,
		PriceMinor: o.Amount, Currency: o.Currency, PanelID: t.Panel.ID, ConfigIDs: t.ids(), LocationID: o.Detail.LocationID, Username: o.Detail.Username,
		Status: store.SvcActive, VolumeBytes: req.DataLimit, ExpiresAt: exp, SubURL: acct.SubURL, OrderID: o.ID,
		CustomGB: o.Detail.CustomGB, CustomDays: o.Detail.CustomDays})
	if err != nil {
		return Outcome{}, err
	}
	if err := s.st.MarkFulfilled(ctx, o.ID, svc.ID); err != nil {
		return Outcome{}, err
	}
	o.Status, o.ServiceID = store.OrderFulfilled, svc.ID
	svc = s.join(ctx, svc)
	return Outcome{Order: o, Service: svc, Links: acct.Links, SubURL: acct.SubURL, Changed: true}, nil
}

// discard removes an account a failed try may have left behind (a timeout
// after the panel already created it), so the next panel's try leaves no
// orphan. Best effort: a panel that is down cannot be cleaned either.
func (s *Sales) discard(ctx context.Context, p store.Panel, username string, cause error) error {
	if !errors.Is(cause, panel.ErrUnavailable) {
		return nil
	}
	drv, err := s.open(ctx, p)
	if err != nil {
		return err
	}
	return drv.DeleteUser(ctx, username)
}

// createOn creates the account, or adopts the one an earlier try of the same
// order already made (V2): ErrExists on the order's own username is success.
func (s *Sales) createOn(ctx context.Context, p store.Panel, req panel.CreateRequest) (*panel.User, error) {
	drv, err := s.open(ctx, p)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", panel.ErrUnavailable, err)
	}
	u, err := drv.CreateUser(ctx, req)
	if errors.Is(err, panel.ErrExists) {
		return drv.GetUser(ctx, req.Username)
	}
	return u, err
}
