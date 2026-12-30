package legs

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Read asks every account of a service for its usage now and adds it up. The
// caller holds the service (Lock). It returns how many answered; cause is why none did. A panel that does not
// answer keeps its last known figure.
func (k *Keeper) Read(ctx context.Context, serviceID int64) (answered int, cause error) {
	list, err := k.Store.Accounts(ctx, serviceID)
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	var online time.Time
	for _, a := range list {
		if !a.Made {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			at := k.Now()
			u, err := k.account(ctx, a)
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				err = k.count(ctx, a, *u, at)
			}
			if err != nil {
				cause = errors.Join(cause, err)
				return
			}
			answered++
			online = latest(online, u.OnlineAt)
		}()
	}
	wg.Wait()
	if answered > 0 {
		return answered, k.Store.SettleUsage(ctx, serviceID, online, k.Now())
	}
	return 0, cause
}

func (k *Keeper) account(ctx context.Context, a store.Account) (*panel.User, error) {
	cctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	_, drv, err := k.driver(cctx, a.PanelID)
	if err != nil {
		return nil, err
	}
	return drv.GetUser(cctx, a.Username)
}

// count records one reading of an account, which the caller loaded while
// holding the service. A reading asked before we last told the panel
// something says nothing about what the panel holds now.
func (k *Keeper) count(ctx context.Context, a store.Account, u panel.User, at time.Time) error {
	if err := k.Store.Count(ctx, a.ServiceID, a.PanelID, u.UsedData, at); err != nil {
		return err
	}
	if a.WrittenAt != nil && !at.After(*a.WrittenAt) {
		return nil
	}
	if repair(&a, u) {
		return k.Store.SaveAccount(ctx, a)
	}
	return nil
}

// Observe takes the accounts a panel listed (asked at readAt), then settles
// and applies every service that has one there: a total that reached the
// volume switches every account off.
func (k *Keeper) Observe(ctx context.Context, panelID int, users map[string]panel.User, readAt time.Time) {
	list, err := k.Store.AccountsOnPanel(ctx, panelID)
	if err != nil {
		k.Log.Warn("subs: accounts of a panel", "panel", panelID, "err", err)
		return
	}
	for _, a := range list {
		u, ok := users[a.Username]
		if !ok {
			continue // the last known figure stays; applying finds out whether it is gone
		}
		if err := k.observed(ctx, a, u, readAt); err != nil {
			k.Log.Warn("subs: record usage", "service", a.ServiceID, "panel", panelID, "err", err)
		}
	}
}

func (k *Keeper) observed(ctx context.Context, a store.Account, u panel.User, readAt time.Time) error {
	defer k.Lock(a.ServiceID)()
	// the listed copy is from before the lock: a renewal, a new link or a sub
	// edit may have written the account since
	list, err := k.Store.Accounts(ctx, a.ServiceID)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(x store.Account) bool { return x.PanelID == a.PanelID })
	if i < 0 {
		return nil
	}
	if err := k.count(ctx, list[i], u, readAt); err != nil {
		return err
	}
	if err := k.Store.SettleUsage(ctx, a.ServiceID, u.OnlineAt, k.Now()); err != nil {
		return err
	}
	return k.applyLocked(ctx, a.ServiceID, false)
}

func latest(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
