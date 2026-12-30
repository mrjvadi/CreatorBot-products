// Package health keeps every panel's health state current: it checks the
// panels that are due, records the outcome, and backs off from the ones that
// keep failing. The state it writes is what decides whether the bot sells
// from a panel (store.SellablePanels): a panel is sold from only while its
// last check passed (V1).
package health

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mrjvadi/products/vpn/internal/inventory"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Timing of the checks.
const (
	HealthyEvery  = time.Minute      // how often a healthy panel is checked
	FirstRetry    = 20 * time.Second // wait after the first failure
	MaxRetry      = 10 * time.Minute // the longest wait between checks of a failing panel
	CheckTimeout  = 20 * time.Second // one check, connection and all
	maxConcurrent = 4
)

// Source is the part of the store the checker uses.
type Source interface {
	DuePanels(ctx context.Context, now time.Time) ([]store.Panel, error)
	SetHealth(ctx context.Context, id int, r store.HealthResult) error
	PostponeCheck(ctx context.Context, id int, next time.Time) error
	SetNoLinks(ctx context.Context, id int, noLinks bool) error
	inventory.Store
}

// Opener builds the driver for a stored panel (it opens the sealed
// credentials, so a failure here is a configuration problem, not an outage).
type Opener func(ctx context.Context, p store.Panel) (panel.Panel, error)

// Checker runs the checks.
type Checker struct {
	src  Source
	open Opener
	now  func() time.Time
	log  *slog.Logger
}

// New builds a checker. now is injected so tests need no clock.
func New(src Source, open Opener, now func() time.Time, log *slog.Logger) *Checker {
	return &Checker{src: src, open: open, now: now, log: log}
}

// Backoff is how long to wait before checking a panel again after streak
// failures in a row (0 = the last check passed): doubling from FirstRetry up
// to MaxRetry.
func Backoff(streak int) time.Duration {
	if streak <= 0 {
		return HealthyEvery
	}
	d := FirstRetry
	for i := 1; i < streak && d < MaxRetry; i++ {
		d *= 2
	}
	return min(d, MaxRetry)
}

// classOutgoing: no outgoing server could carry the request to the panel.
const classOutgoing = "outgoing"

// Class names a failure without carrying the panel's own words.
func Class(err error) string {
	switch {
	case errors.Is(err, panel.ErrOutgoing):
		return classOutgoing
	case errors.Is(err, panel.ErrAuth):
		return "auth"
	case errors.Is(err, panel.ErrOutOfStock):
		return "out_of_stock"
	case errors.Is(err, panel.ErrRejected):
		return "rejected"
	case errors.Is(err, panel.ErrUnavailable):
		return "unavailable"
	default:
		return "other"
	}
}

// Sweep checks every due panel once and returns how many it checked. A
// cancelled context records nothing: shutting down is not a panel outage.
func (c *Checker) Sweep(ctx context.Context) int {
	due, err := c.src.DuePanels(ctx, c.now())
	if err != nil {
		if ctx.Err() == nil {
			c.log.Warn("health: listing due panels", "err", err)
		}
		return 0
	}
	var wg sync.WaitGroup
	sem := make(chan struct{}, maxConcurrent)
	for _, p := range due {
		sem <- struct{}{}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			c.check(ctx, p)
		}()
	}
	wg.Wait()
	return len(due)
}

func (c *Checker) check(ctx context.Context, p store.Panel) {
	cctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()
	class, drv, err := c.probe(cctx, p)
	if ctx.Err() != nil {
		return
	}
	if class == classOutgoing {
		// The panel was never reached: its state and fail streak stay.
		if werr := c.src.PostponeCheck(ctx, p.ID, c.now().Add(FirstRetry)); werr != nil {
			c.log.Warn("health: postponing a check", "panel", p.ID, "err", werr)
		}
		return
	}
	res := store.HealthResult{Healthy: err == nil, ErrClass: class, At: c.now()}
	if err != nil {
		res.FailStreak = p.FailStreak + 1
	}
	res.NextAt = res.At.Add(Backoff(res.FailStreak))
	if werr := c.src.SetHealth(ctx, p.ID, res); werr != nil {
		c.log.Warn("health: recording a check", "panel", p.ID, "err", werr)
		return
	}
	c.report(p, res, err)
	if res.Healthy {
		c.links(cctx, p, drv)
		c.configs(cctx, p, drv)
	}
}

// configs keeps the list of what the panel can sell current.
func (c *Checker) configs(ctx context.Context, p store.Panel, drv panel.Panel) {
	if !inventory.Due(p, c.now()) {
		return
	}
	if err := inventory.Sync(ctx, c.src, p.ID, drv, c.now()); err != nil {
		c.log.Warn("health: reading configs", "panel", p.ID, "err", err)
	}
}

// links marks a panel that would sell with neither a subscription address nor
// configs.
func (c *Checker) links(ctx context.Context, p store.Panel, drv panel.Panel) {
	missing := false
	if src, ok := drv.(panel.SubSource); ok {
		_, state := src.SubscriptionAddress(ctx)
		missing = state != panel.SubOK
	}
	if configs, ok := drv.(panel.ConfigSource); ok && missing {
		missing = !configs.ServesConfigs(ctx)
	}
	if missing == p.NoLinks {
		return
	}
	if err := c.src.SetNoLinks(ctx, p.ID, missing); err != nil {
		c.log.Warn("health: recording links", "panel", p.ID, "err", err)
	}
}

// probe opens the panel and asks it; a failure to open is a configuration
// problem ("config"), a failing answer is classified.
func (c *Checker) probe(ctx context.Context, p store.Panel) (class string, drv panel.Panel, err error) {
	drv, err = c.open(ctx, p)
	if err != nil {
		return "config", nil, err
	}
	if err := drv.Health(ctx); err != nil {
		return Class(err), nil, err
	}
	return "", drv, nil
}

// report logs the changes of state, not every pass.
func (c *Checker) report(p store.Panel, res store.HealthResult, err error) {
	switch {
	case !res.Healthy && p.Health != store.HealthUnhealthy:
		c.log.Warn("panel is unhealthy: not sold from until it passes again", "panel", p.ID, "name", p.Name, "class", res.ErrClass, "err", err)
	case res.Healthy && p.Health == store.HealthUnhealthy:
		c.log.Info("panel recovered", "panel", p.ID, "name", p.Name)
	}
}
