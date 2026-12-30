// Package legs keeps the accounts of a service that has a sub: one account per
// panel, one volume and one end date for all of them (SPEC-SUBS.md). Whatever
// changes a service writes it to the store first; this package then brings
// every account to it, once now and again from the job until each panel did.
// Every step is idempotent. A service without a sub has no accounts here and
// is never touched.
package legs

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	// callTimeout bounds what one account asks of its panel in one pass.
	callTimeout = 15 * time.Second
	// sweepBatch is the most services one job round looks at.
	sweepBatch = 500
	// firstRetry doubles with each failure up to maxRetry.
	firstRetry = 30 * time.Second
	maxRetry   = 10 * time.Minute
	stripes    = 64
)

// Options is what New needs. Lines reads an account's lines from its panel
// (delivery.Resolver.Configs); Now and Log may be nil.
type Options struct {
	Store *store.Store
	Open  func(ctx context.Context, p store.Panel) (panel.Panel, error)
	Lines func(ctx context.Context, v store.Service, p store.Panel) []string
	Now   func() time.Time
	Log   *slog.Logger
}

// Keeper keeps accounts. It is safe for concurrent use; one instance has one.
type Keeper struct {
	Options
	locks  [stripes]sync.Mutex
	mu     sync.Mutex
	cursor int64 // where the next sweep goes on
}

// New builds a keeper.
func New(o Options) (*Keeper, error) {
	if o.Store == nil || o.Open == nil {
		return nil, errors.New("legs: a store and an opener are required")
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	return &Keeper{Options: o}, nil
}

// Lock holds a service still, so that a purchase reads and writes it alone and
// two passes never work on the same accounts.
func (k *Keeper) Lock(serviceID int64) (unlock func()) {
	m := &k.locks[serviceID%stripes] // ids are positive
	m.Lock()
	return m.Unlock
}

// Apply brings the accounts of a service to what its record says, adding the
// ones its sub needs. now skips the wait after a failure (an action somebody
// just took). What could not be done is kept on the account and tried again.
func (k *Keeper) Apply(ctx context.Context, serviceID int64, now bool) error {
	defer k.Lock(serviceID)()
	return k.applyLocked(ctx, serviceID, now)
}

// Sweep applies the next batch of services that have, or need, accounts.
func (k *Keeper) Sweep(ctx context.Context) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	ids, err := k.Store.SubWork(ctx, k.cursor, sweepBatch)
	if err != nil {
		k.Log.Warn("subs: list services", "err", err)
		return 0
	}
	n := 0
	for _, id := range ids {
		if ctx.Err() != nil {
			break
		}
		if err := k.Apply(ctx, id, false); err != nil {
			k.Log.Warn("subs: apply", "service", id, "err", err)
			continue
		}
		n++
	}
	k.cursor = 0
	if len(ids) == sweepBatch {
		k.cursor = ids[len(ids)-1]
	}
	return n
}

// Multi reports whether a service has accounts: its usage, limits and state
// are then kept here and not by the single-panel paths.
func (k *Keeper) Multi(ctx context.Context, serviceID int64) bool {
	list, err := k.Store.Accounts(ctx, serviceID)
	return err == nil && len(list) > 0
}

// Pending names the panels whose account a service still waits for.
func (k *Keeper) Pending(ctx context.Context, serviceID int64) []string {
	list, err := k.Store.Accounts(ctx, serviceID)
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range list {
		if a.Made {
			continue
		}
		if p, err := k.Store.Panel(ctx, a.PanelID); err == nil {
			out = append(out, p.Name)
		}
	}
	return out
}

func (k *Keeper) driver(ctx context.Context, panelID int) (store.Panel, panel.Panel, error) {
	p, err := k.Store.Panel(ctx, panelID)
	if err != nil {
		return p, nil, err
	}
	drv, err := k.Open(ctx, p)
	if err != nil {
		return p, nil, errors.Join(panel.ErrUnavailable, err)
	}
	return p, drv, nil
}

// Shared reports whether a service is kept by this package: it has accounts,
// or a sub that asks for them.
func (k *Keeper) Shared(ctx context.Context, serviceID int64) (bool, error) {
	list, err := k.Store.Accounts(ctx, serviceID)
	if err != nil || len(list) > 0 {
		return len(list) > 0, err
	}
	plan, err := k.Store.SubFor(ctx, serviceID)
	return len(plan.Lines) > 0, err
}

// EnsureLocked records the accounts a service's sub asks for, without asking
// any panel. The caller holds the service (Lock).
func (k *Keeper) EnsureLocked(ctx context.Context, serviceID int64) error {
	_, _, err := k.load(ctx, serviceID)
	return err
}

// ApplyLocked is Apply for a caller that already holds the service.
func (k *Keeper) ApplyLocked(ctx context.Context, serviceID int64, now bool) error {
	return k.applyLocked(ctx, serviceID, now)
}
