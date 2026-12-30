package sales

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// fulfilChange handles renew, extra volume and extra days: absolute targets
// computed from the service as it is, pushed to the panel, then written with
// the order's closing in one transaction (so it applies once).
func (s *Sales) fulfilChange(ctx context.Context, o store.Order) (Outcome, error) {
	defer s.legs.Lock(o.ServiceID)()
	// read again under the lock: two orders of one service apply one after the other
	if cur, err := s.st.Order(ctx, o.ID); err != nil || cur.Status != store.OrderPaid {
		return s.fulfilled(ctx, cur, err)
	}
	v, err := s.st.Service(ctx, o.ServiceID)
	if err != nil {
		return Outcome{}, err
	}
	shared, err := s.legs.Shared(ctx, v.ID)
	if err != nil {
		return Outcome{}, err
	}
	if shared {
		return s.fulfilShared(ctx, o, v)
	}
	pn, err := s.st.Panel(ctx, v.PanelID)
	if err != nil {
		return Outcome{}, err
	}
	drv, err := s.open(ctx, pn)
	if err != nil {
		return Outcome{}, failed(fmt.Errorf("%w: %w", panel.ErrUnavailable, err))
	}
	acct, err := drv.GetUser(ctx, v.Username)
	if err != nil {
		return Outcome{}, failed(err)
	}
	vol, exp, err := s.targets(ctx, o, v)
	if err != nil {
		return Outcome{}, err
	}
	updated, err := pushChange(ctx, drv, o.Kind, v.Username, acct, vol, exp)
	if err != nil {
		return Outcome{}, failed(err)
	}
	change := serviceChange(o.Kind, vol, exp)
	changed, err := s.st.FulfillOrder(ctx, o.ID, v.ID, change)
	if err != nil {
		return Outcome{}, err
	}
	nv, err := s.st.Service(ctx, v.ID)
	o.Status = store.OrderFulfilled
	return Outcome{Order: o, Service: nv, Links: updated.Links, SubURL: firstNonEmpty(updated.SubURL, nv.SubURL), Changed: changed}, err
}

// pushChange sends the absolute targets to the panel. A renewal first resets
// the usage, so the new package starts empty; a dead account is switched on
// again after the update (V5).
func pushChange(ctx context.Context, drv panel.Panel, kind, username string, before *panel.User, vol int64, exp *time.Time) (*panel.User, error) {
	if kind == store.KindRenew {
		if err := drv.ResetUsage(ctx, username); err != nil {
			return nil, err
		}
	}
	upd := panel.UpdateRequest{DataLimit: &vol, ExpiresAt: exp}
	if exp == nil {
		var never time.Time
		upd.ExpiresAt = &never
	}
	updated, err := drv.UpdateUser(ctx, username, upd)
	if err != nil {
		return nil, err
	}
	if before.Status != panel.StatusActive || updated.Status != panel.StatusActive {
		if err := drv.EnableUser(ctx, username); err != nil {
			return nil, err
		}
	}
	return updated, nil
}

// serviceChange is what the bot's own record takes from a finished change.
func serviceChange(kind string, vol int64, exp *time.Time) store.ServiceChange {
	zero := time.Time{}
	change := store.ServiceChange{VolumeBytes: &vol, ExpiresAt: &zero, Status: store.SvcActive, ResetReminders: true}
	if exp != nil {
		change.ExpiresAt = exp
	}
	if kind == store.KindRenew {
		used := int64(0)
		change.UsedBytes = &used
	}
	return change
}

// targets are the limit (bytes, 0 = unlimited) and end date (nil = never) the
// service has after the order, from what it has now.
func (s *Sales) targets(ctx context.Context, o store.Order, v store.Service) (int64, *time.Time, error) {
	now := s.now()
	vol, exp := v.VolumeBytes, v.ExpiresAt
	switch o.Kind {
	case store.KindRenew:
		prod, err := s.planOf(ctx, o)
		if errors.Is(err, store.ErrNotFound) {
			return 0, nil, &panelFailure{class: "product_gone", err: err}
		}
		if err != nil {
			return 0, nil, err
		}
		vol = 0
		if prod.VolumeGB != nil { // the usage is reset by the renewal, so the cap is the package itself
			vol = limitBytes(prod.VolumeGB)
		}
		t := latest(now, v.ExpiresAt).AddDate(0, 0, prod.Days)
		exp = &t
	case store.KindExtraVolume:
		if vol > 0 {
			vol += int64(o.Detail.ExtraGB) * gib
		}
	case store.KindExtraDays:
		if exp != nil {
			t := latest(now, exp).AddDate(0, 0, o.Detail.ExtraDays)
			exp = &t
		}
	}
	return vol, exp, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fulfilled answers for an order somebody else finished while this one waited.
func (s *Sales) fulfilled(ctx context.Context, o store.Order, err error) (Outcome, error) {
	if err != nil {
		return Outcome{}, err
	}
	v, err := s.st.Service(ctx, o.ServiceID)
	return Outcome{Order: o, Service: v}, err
}
