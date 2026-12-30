package legs

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/health"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// load reads a service with its sub and accounts, adding the missing ones.
func (k *Keeper) load(ctx context.Context, id int64) (subject, []store.Account, error) {
	s := subject{now: k.Now()}
	var err error
	if s.v, err = k.Store.Service(ctx, id); err != nil {
		return s, nil, err
	}
	plan, err := k.Store.SubFor(ctx, id)
	if err != nil {
		return s, nil, err
	}
	s.plan = plan.Lines
	configs, err := k.Store.ServiceConfigs(ctx, id)
	if err != nil {
		return s, nil, err
	}
	s.own = refs(configs)
	list, err := k.Store.Accounts(ctx, id)
	if err != nil {
		return s, nil, err
	}
	if len(s.plan) > 0 {
		if list, err = k.ensure(ctx, s, list); err != nil {
			return s, nil, err
		}
	}
	for _, a := range list {
		s.total += a.Counted
	}
	s.covered = covers(s.targets(), list)
	return s, list, nil
}

// ensure adds the service's own account, which takes over the usage counted so
// far, and one for every other panel of the sub.
func (k *Keeper) ensure(ctx context.Context, s subject, list []store.Account) ([]store.Account, error) {
	have := func(id int) bool {
		return slices.ContainsFunc(list, func(a store.Account) bool { return a.PanelID == id })
	}
	added := false
	if !have(s.v.PanelID) {
		on := s.v.Status == store.SvcActive || s.v.Status == store.SvcLimited
		err := k.Store.AddAccount(ctx, store.Account{ServiceID: s.v.ID, PanelID: s.v.PanelID, Username: s.v.Username, Made: true,
			Counted: s.v.UsedBytes, LastRemote: s.v.UsedBytes, SubURL: s.v.SubURL,
			Applied: store.Applied{On: on, Volume: s.v.VolumeBytes, Limit: s.v.VolumeBytes, Expire: unix(s.v.ExpiresAt), Inbounds: s.own}})
		if err != nil {
			return nil, err
		}
		added = true
	}
	for _, id := range panelsOf(s.plan) {
		if have(id) || id == s.v.PanelID {
			continue
		}
		p, err := k.Store.Panel(ctx, id)
		if err != nil {
			return nil, err
		}
		if !p.Enabled {
			continue // a panel switched off takes no new account
		}
		name, err := k.accountName(ctx, s.v, id)
		if err != nil {
			return nil, err
		}
		if err := k.Store.AddAccount(ctx, store.Account{ServiceID: s.v.ID, PanelID: id, Username: name}); err != nil {
			return nil, err
		}
		added = true
	}
	if !added {
		return list, nil
	}
	return k.Store.Accounts(ctx, s.v.ID)
}

// accountName is the service's own name when we generated it for a sale and
// the panel has no other service of that name, else a name only this service
// can have. Either way a retry finds the account it made.
func (k *Keeper) accountName(ctx context.Context, v store.Service, panelID int) (string, error) {
	if v.OrderID != 0 || v.Trial {
		_, err := k.Store.ServiceByRemote(ctx, panelID, v.Username)
		if errors.Is(err, store.ErrNotFound) {
			return v.Username, nil
		}
		if err != nil {
			return "", err
		}
	}
	sum := sha256.Sum256([]byte(k.Store.Instance() + ":" + strconv.FormatInt(v.ID, 10) + ":" + strconv.Itoa(panelID)))
	return v.Username[:min(len(v.Username), 22)] + "_" + hex.EncodeToString(sum[:4]), nil
}

func (k *Keeper) applyLocked(ctx context.Context, id int64, now bool) error {
	s, list, err := k.load(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	if err != nil || len(list) == 0 {
		return err
	}
	var wg sync.WaitGroup
	errs := make([]error, len(list))
	for i, a := range list {
		if !now && a.NextTry != nil && a.NextTry.After(s.now) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = k.one(ctx, s, a)
		}()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// one brings one account to its state and records how it went. Only a failure
// of our own database is returned: a panel's is kept on the account.
func (k *Keeper) one(ctx context.Context, s subject, a store.Account) error {
	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	if s.v.Status == store.SvcRemoved {
		return k.remove(ctx, cctx, s, a)
	}
	w := s.want(a)
	if !a.Made && !w.On {
		if !w.wanted && a.Tries == 0 {
			return k.Store.DeleteAccount(ctx, a.ServiceID, a.PanelID)
		}
		return nil
	}
	p, drv, err := k.driver(cctx, a.PanelID)
	if err == nil {
		before := a
		err = k.converge(cctx, drv, s, &a)
		if changed(before, a) {
			now := k.Now()
			a.WrittenAt = &now
		}
	}
	if err == nil {
		k.refresh(ctx, s.v, p, &a)
	}
	return k.record(ctx, s.now, a, err)
}

// changed reports whether a pass told the panel anything.
func changed(before, after store.Account) bool {
	b, a := before.Applied, after.Applied
	return before.Made != after.Made || before.SubURL != after.SubURL || b.On != a.On || b.Limit != a.Limit ||
		b.Expire != a.Expire || b.Device != a.Device || !slices.Equal(b.Inbounds, a.Inbounds)
}

// record saves the account with the outcome of the pass.
func (k *Keeper) record(ctx context.Context, now time.Time, a store.Account, cause error) error {
	a.LastError, a.NextTry = "", nil
	if cause != nil {
		a.LastError = health.Class(cause)
		if errors.Is(cause, panel.ErrUnsupported) {
			a.LastError = "unsupported"
		}
		a.Tries++
		wait := min(firstRetry<<min(a.Tries-1, 10), maxRetry)
		next := now.Add(wait)
		a.NextTry = &next
		k.Log.Info("subs: a panel did not take a change", "service", a.ServiceID, "panel", a.PanelID, "class", a.LastError)
	} else {
		a.Tries = 0
	}
	return k.Store.SaveAccount(ctx, a)
}

// remove deletes the account of a removed service, also one whose creation was
// only tried, since it may exist.
func (k *Keeper) remove(ctx, cctx context.Context, s subject, a store.Account) error {
	if a.Made || a.Tries > 0 {
		_, drv, err := k.driver(cctx, a.PanelID)
		if err == nil {
			err = drv.DeleteUser(cctx, a.Username)
		}
		if err != nil && !errors.Is(err, panel.ErrNotFound) {
			return k.record(ctx, s.now, a, err)
		}
	}
	return k.Store.DeleteAccount(ctx, a.ServiceID, a.PanelID)
}
