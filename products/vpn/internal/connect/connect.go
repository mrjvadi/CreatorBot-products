// Package connect turns a stored panel into a live driver: it opens the
// sealed credentials, and gives a manual panel its stock on Postgres. It is
// the one place where secrets leave the store, and they go straight into the
// driver, never into a log or a reply.
package connect

import (
	"context"
	"fmt"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/manual"
	"github.com/mrjvadi/products/vpn/internal/panel/registry"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Source is the part of the store the connection needs.
type Source interface {
	PanelConfig(ctx context.Context, id int) (panel.Config, error)
	Stock(panelID int) *store.PanelStock
}

// Open builds the driver for p.
func Open(ctx context.Context, src Source, p store.Panel) (panel.Panel, error) {
	cfg, err := src.PanelConfig(ctx, p.ID)
	if err != nil {
		return nil, fmt.Errorf("connect panel %d: %w", p.ID, err)
	}
	var opts []registry.Option
	if cfg.Kind == panel.KindManual {
		var stock manual.Stock = src.Stock(p.ID)
		opts = append(opts, registry.WithStock(stock))
	}
	drv, err := registry.New(cfg, opts...)
	if err != nil {
		return nil, fmt.Errorf("connect panel %d: %w", p.ID, err)
	}
	return drv, nil
}
