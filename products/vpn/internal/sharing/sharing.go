// Package sharing notices a service used from too many addresses at once,
// which usually means its link was passed around. It only tells the admins:
// nothing is ever switched off.
package sharing

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	// Every is the shortest time between two alerts about one service.
	Every = 24 * time.Hour
	// recent: only an account the panel saw this lately is asked about.
	recent = time.Hour
)

// Store is what the check reads; *store.Store implements it.
type Store interface {
	Settings(ctx context.Context) (map[string]string, error)
	Panels(ctx context.Context) ([]store.Panel, error)
	ServicesOnPanel(ctx context.Context, panelID int) ([]store.Service, error)
	ClaimShareAlert(ctx context.Context, serviceID int64, addresses int, now time.Time, every time.Duration) (bool, error)
}

// Alerter tells the admins who manage users.
type Alerter interface {
	ShareAlert(ctx context.Context, v store.Service, addresses, limit int)
}

// Checker runs the check.
type Checker struct {
	Store Store
	Open  func(ctx context.Context, p store.Panel) (panel.Panel, error)
	Alert Alerter
	Now   func() time.Time
	Log   *slog.Logger
}

// Run looks at every panel that reports addresses.
func (c Checker) Run(ctx context.Context) {
	stored, err := c.Store.Settings(ctx)
	if err != nil {
		c.Log.Warn("sharing: settings", "err", err)
		return
	}
	limit := settings.Parse(stored).ShareIPLimit
	if limit <= 0 {
		return
	}
	panels, err := c.Store.Panels(ctx)
	if err != nil {
		c.Log.Warn("sharing: panels", "err", err)
		return
	}
	for _, p := range panels {
		if p.Enabled && p.Kind == panel.KindXUI {
			c.panel(ctx, p, limit)
		}
	}
}

func (c Checker) panel(ctx context.Context, p store.Panel, limit int) {
	drv, err := c.Open(ctx, p)
	if err != nil {
		return
	}
	lister, ok := drv.(panel.IPLister)
	if !ok || !panel.CapsOf(drv).ConnectedIPs {
		return
	}
	services, err := c.Store.ServicesOnPanel(ctx, p.ID)
	if err != nil {
		c.Log.Warn("sharing: services", "panel", p.ID, "err", err)
		return
	}
	now := c.Now()
	for _, v := range services {
		if ctx.Err() != nil {
			return
		}
		if v.Status != store.SvcActive || v.OnlineAt == nil || now.Sub(*v.OnlineAt) > recent {
			continue
		}
		ips, err := lister.ConnectedIPs(ctx, v.Username)
		if err != nil {
			c.Log.Info("sharing: panel did not answer", "panel", p.ID, "err", err)
			continue
		}
		c.judge(ctx, v, distinct(ips), limit)
	}
}

func (c Checker) judge(ctx context.Context, v store.Service, n, limit int) {
	if n <= limit {
		return
	}
	mine, err := c.Store.ClaimShareAlert(ctx, v.ID, n, c.Now(), Every)
	if err != nil {
		c.Log.Warn("sharing: record", "service", v.ID, "err", err)
		return
	}
	if mine {
		c.Alert.ShareAlert(ctx, v, n, limit)
	}
}

func distinct(ips []string) int {
	seen := map[string]bool{}
	for _, ip := range ips {
		if ip != "" {
			seen[ip] = true
		}
	}
	return len(seen)
}
