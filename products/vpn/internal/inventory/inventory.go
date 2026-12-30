// Package inventory reads what a panel can sell and records it as configs.
package inventory

import (
	"context"
	"fmt"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Every is how often a healthy panel's configs are read again.
const Every = 5 * time.Minute

// Store records an inventory; *store.Store implements it.
type Store interface {
	SyncConfigs(ctx context.Context, panelID int, inv panel.Inventory, now time.Time) error
}

// Due reports whether the panel's configs should be read again.
func Due(p store.Panel, now time.Time) bool {
	return p.ConfigsSyncedAt == nil || now.Sub(*p.ConfigsSyncedAt) >= Every
}

// Sync reads the panel's configs and records them. A panel that cannot list
// any keeps the one it was created with.
func Sync(ctx context.Context, st Store, panelID int, drv panel.Panel, now time.Time) error {
	lister, ok := drv.(panel.Lister)
	if !ok {
		return nil
	}
	inv, err := lister.ListConfigs(ctx)
	if err != nil {
		return fmt.Errorf("list configs: %w", err)
	}
	return st.SyncConfigs(ctx, panelID, inv, now)
}
