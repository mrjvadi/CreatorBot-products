package jobs

// What one sync makes of the state and limits a panel reports.

import (
	"context"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// mergeStatus is the state to store given ours and the panel's. We switch
// accounts off ourselves (expiry), so a disabled account stays «expired» or
// «disabled» as we recorded it instead of flapping.
func mergeStatus(ours string, theirs panel.Status) string {
	switch theirs {
	case panel.StatusActive:
		return store.SvcActive
	case panel.StatusLimited:
		return store.SvcLimited
	case panel.StatusExpired:
		return store.SvcExpired
	case panel.StatusOnHold:
		return store.SvcOnHold
	}
	if ours == store.SvcExpired || ours == store.SvcDisabled {
		return ours
	}
	return store.SvcDisabled
}

// restore puts our limit and end date back on a panel that lowered them (V6).
// It returns whether it had to.
func (j *Jobs) restore(ctx context.Context, drv panel.Panel, v store.Service, u panel.User) bool {
	if v.Status == store.SvcExpired || v.Status == store.SvcDisabled {
		return false // an account we switched off is not given its limits back by a sync
	}
	var upd panel.UpdateRequest
	need := false
	if v.VolumeBytes > 0 && u.DataLimit != 0 && u.DataLimit < v.VolumeBytes {
		lim := v.VolumeBytes
		upd.DataLimit, need = &lim, true
	}
	if v.ExpiresAt != nil && !u.ExpiresAt.IsZero() && u.ExpiresAt.Before(*v.ExpiresAt) {
		upd.ExpiresAt, need = v.ExpiresAt, true
	}
	if !need {
		return false
	}
	if _, err := drv.UpdateUser(ctx, v.Username, upd); err != nil {
		j.log.Warn("sync: could not restore a lowered limit", "service", v.ID, "err", err)
		return false
	}
	return true
}
