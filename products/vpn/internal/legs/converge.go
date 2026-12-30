package legs

import (
	"context"
	"errors"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// converge does what is left to do on the panel, keeping a.Applied to what the
// panel was told, so a pass that stops half way goes on from there.
func (k *Keeper) converge(ctx context.Context, drv panel.Panel, s subject, a *store.Account) error {
	if !a.Made {
		return k.create(ctx, drv, s, a)
	}
	if a.ResetDue {
		if err := drv.ResetUsage(ctx, a.Username); err != nil {
			return k.lost(a, s, err)
		}
		if err := k.Store.ResetDone(ctx, a.ServiceID, a.PanelID, k.Now()); err != nil {
			return err
		}
		a.LastRemote, a.ResetDue = 0, false
	}
	w := s.want(*a)
	if err := revoke(ctx, drv, a); err != nil {
		return err
	}
	if err := k.MarkRevoked(ctx, a); err != nil {
		return err
	}
	if err := joinConfigs(ctx, drv, a, w); err != nil {
		return k.lost(a, s, err)
	}
	raised, err := limits(ctx, drv, a, w)
	if err != nil {
		return k.lost(a, s, err)
	}
	if err := toggle(ctx, drv, a, w, raised); err != nil {
		return k.lost(a, s, err)
	}
	return device(ctx, drv, a, w)
}

// lost: an extra account that vanished from its panel is made again. The
// service's own is never remade by a guess: an admin looks.
func (k *Keeper) lost(a *store.Account, s subject, err error) error {
	if errors.Is(err, panel.ErrNotFound) && a.PanelID != s.v.PanelID {
		a.Made, a.Applied, a.SubURL, a.Links = false, store.Applied{}, "", nil
	}
	return err
}

// create makes the account, or takes over the one an earlier try made.
func (k *Keeper) create(ctx context.Context, drv panel.Panel, s subject, a *store.Account) error {
	// a new account has used nothing: its limit is exactly what is left
	remade := a.LastRemote > 0
	a.LastRemote = 0
	w := s.want(*a)
	u, err := drv.CreateUser(ctx, panel.CreateRequest{Username: a.Username, Inbounds: w.Inbounds, DataLimit: w.Limit, ExpiresAt: timeOf(w.Expire)})
	if errors.Is(err, panel.ErrExists) {
		if u, err = drv.GetUser(ctx, a.Username); err != nil {
			return err
		}
		a.Made, a.SubURL = true, u.SubURL
		a.Applied = store.Applied{On: !w.On, Volume: -1, Limit: -1, Expire: -1}
		return k.converge(ctx, drv, s, a)
	}
	if err != nil {
		return err
	}
	a.Made, a.SubURL, a.Applied, a.LinksAt = true, u.SubURL, w.Applied, nil
	if remade { // the stored counter was the lost account's
		if err := k.Store.ResetDone(ctx, a.ServiceID, a.PanelID, k.Now()); err != nil {
			return err
		}
	}
	a.Applied.Device = 0 // a new account has no device limit yet
	return device(ctx, drv, a, w)
}

// revoke replaces the account's link when that was asked and the panel can.
func revoke(ctx context.Context, drv panel.Panel, a *store.Account) error {
	r, ok := drv.(panel.SubRevoker)
	if !a.RevokeDue || !ok {
		return nil
	}
	u, err := r.RevokeSub(ctx, a.Username)
	if err != nil {
		return err
	}
	a.SubURL, a.LinksAt, a.Links = u.SubURL, nil, nil
	return nil
}

// MarkRevoked clears a revoke that was done, or cannot be.
func (k *Keeper) MarkRevoked(ctx context.Context, a *store.Account) error {
	if !a.RevokeDue {
		return nil
	}
	a.RevokeDue = false
	return k.Store.MarkRevoke(ctx, a.ServiceID, a.PanelID, false)
}

func joinConfigs(ctx context.Context, drv panel.Panel, a *store.Account, w state) error {
	if !w.wanted || len(w.Inbounds) == 0 || sameSet(a.Applied.Inbounds, w.Inbounds) {
		return nil
	}
	j, ok := drv.(panel.InboundSetter)
	if !ok {
		return panel.ErrUnsupported
	}
	if err := j.SetInbounds(ctx, a.Username, w.Inbounds); err != nil {
		return err
	}
	a.Applied.Inbounds, a.LinksAt, a.Links = w.Inbounds, nil, nil
	return nil
}

// limits writes the volume and end date when they differ; raised reports that
// the account may now do more than before.
func limits(ctx context.Context, drv panel.Panel, a *store.Account, w state) (raised bool, err error) {
	var upd panel.UpdateRequest
	if limitStale(a.Applied, w.Applied) {
		upd.DataLimit = &w.Limit
		raised = w.Limit == 0 || w.Limit > a.Applied.Limit
	}
	if a.Applied.Expire != w.Expire {
		t := timeOf(w.Expire)
		upd.ExpiresAt = &t
		raised = raised || w.Expire == 0 || w.Expire > a.Applied.Expire
	}
	if upd.DataLimit == nil && upd.ExpiresAt == nil {
		return false, nil
	}
	if _, err := drv.UpdateUser(ctx, a.Username, upd); err != nil {
		return false, err
	}
	if upd.DataLimit != nil {
		a.Applied.Limit, a.Applied.Volume = w.Limit, w.Volume
	}
	a.Applied.Expire = w.Expire
	return raised, nil
}

// toggle switches the account on or off; one given more is switched on again,
// since a panel keeps a used-up account off (V5).
func toggle(ctx context.Context, drv panel.Panel, a *store.Account, w state, raised bool) error {
	var err error
	switch {
	case w.On && (!a.Applied.On || raised):
		err = drv.EnableUser(ctx, a.Username)
	case !w.On && a.Applied.On:
		err = drv.DisableUser(ctx, a.Username)
	default:
		return nil
	}
	if err == nil {
		a.Applied.On = w.On
	}
	return err
}

func device(ctx context.Context, drv panel.Panel, a *store.Account, w state) error {
	l, ok := drv.(panel.DeviceLimiter)
	if !ok || a.Applied.Device == w.Device {
		return nil
	}
	if err := l.SetDeviceLimit(ctx, a.Username, w.Device); err != nil {
		return err
	}
	a.Applied.Device = w.Device
	return nil
}
