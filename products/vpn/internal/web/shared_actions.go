package web

// Actions on a service with several accounts: the record is changed first and
// package legs brings every account to it, now and until each panel did.

import (
	"fmt"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// shared runs a panel action on a service that has, or asks for, several
// accounts; ok is false when it has none and the usual path applies.
func (s *session) shared(v store.Service, a actionBody) (changed, ok bool, err error) {
	k := s.h.Keeper
	if k == nil {
		return false, false, nil
	}
	if ok, err = k.Shared(s.ctx, v.ID); err != nil || !ok {
		return false, err != nil, err
	}
	defer k.Lock(v.ID)()
	if err := k.EnsureLocked(s.ctx, v.ID); err != nil {
		return false, true, err
	}
	if v, err = s.h.Store.Service(s.ctx, v.ID); err != nil {
		return false, true, err
	}
	if changed, err = s.record(v, a); err != nil {
		return changed, true, err
	}
	if err := s.h.Store.SettleUsage(s.ctx, v.ID, time.Time{}, s.now); err != nil {
		return true, true, wrapStore(err)
	}
	if err := k.ApplyLocked(s.ctx, v.ID, true); err != nil {
		return true, true, wrapStore(err)
	}
	if a.Type == actRevokeSub {
		return true, true, s.revoked(v)
	}
	return changed, true, nil
}

// record writes what the action changes on our side.
func (s *session) record(v store.Service, a actionBody) (bool, error) {
	switch a.Type {
	case actEnable, actDisable:
		return s.switchRecord(v, a.Type == actEnable)
	case actAddGB, actReduceGB, actAddDays:
		return s.limitRecord(v, a)
	case actResetUsage:
		zero := int64(0)
		return true, s.write(v, store.ServiceChange{UsedBytes: &zero, ResetReminders: true})
	case actRenew:
		return s.renewRecord(v, a)
	case actDelete:
		if !a.OnPanel {
			if err := s.h.Store.DeleteAccount(s.ctx, v.ID, 0); err != nil {
				return false, err
			}
		}
		return true, s.write(v, store.ServiceChange{Status: store.SvcRemoved})
	case actDeviceLimit:
		return true, s.h.Store.SetServiceDeviceLimit(s.ctx, v.ID, *a.Limit)
	case actRevokeSub:
		return true, s.h.Store.MarkRevoke(s.ctx, v.ID, 0, true)
	case actClearIPs:
		return s.clearIPs(v)
	}
	return false, errInvalid
}

func (s *session) switchRecord(v store.Service, on bool) (bool, error) {
	if on && v.Status != store.SvcDisabled && v.Status != store.SvcExpired {
		return false, errUnchanged
	}
	if !on && v.Status == store.SvcDisabled {
		return false, errUnchanged
	}
	next := store.SvcDisabled
	if on {
		next = store.SvcActive
	}
	return true, s.write(v, store.ServiceChange{Status: next})
}

func (s *session) limitRecord(v store.Service, a actionBody) (bool, error) {
	ch, _, err := s.newLimits(v, a)
	if err != nil {
		return false, err
	}
	if v.Status == store.SvcLimited || v.Status == store.SvcExpired {
		ch.Status = store.SvcActive // the total and the end date settle it again
	}
	return true, s.write(v, ch)
}

func (s *session) renewRecord(v store.Service, a actionBody) (bool, error) {
	prod, err := s.product(a.ProductID)
	if err != nil {
		return false, err
	}
	vol, exp := s.packageOf(v, prod)
	zero := int64(0)
	return true, s.write(v, store.ServiceChange{VolumeBytes: &vol, UsedBytes: &zero, ExpiresAt: &exp, Status: store.SvcActive, ResetReminders: true})
}

// clearIPs forgets the addresses on every account whose panel can.
func (s *session) clearIPs(v store.Service) (bool, error) {
	list, err := s.h.Store.Accounts(s.ctx, v.ID)
	if err != nil {
		return false, err
	}
	done := false
	var failed []string
	for _, a := range list {
		drv, err := s.driver(a.PanelID)
		if err != nil {
			failed = append(failed, err.Error())
			continue
		}
		if c, ok := drv.(panel.IPClearer); ok && a.Made {
			if err := c.ClearIPs(s.ctx, a.Username); err != nil {
				failed = append(failed, err.Error())
				continue
			}
			done = true
		}
	}
	switch {
	case done:
		return true, nil
	case len(failed) > 0:
		return false, fmt.Errorf("%w: %s", panel.ErrUnavailable, strings.Join(failed, "; "))
	}
	return false, panel.ErrUnsupported
}

// revoked replaces our page token with the old links, as for a single panel.
func (s *session) revoked(v store.Service) error {
	list, err := s.h.Store.Accounts(s.ctx, v.ID)
	if err != nil {
		return wrapStore(err)
	}
	sub := ""
	for _, a := range list {
		if a.PanelID == v.PanelID {
			sub = a.SubURL
		}
	}
	return wrapStore(s.h.Store.RecordRevoked(s.ctx, v.ID, sub, s.now))
}
