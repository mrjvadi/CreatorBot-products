package jobs

// Services with accounts on several panels are kept by package legs; the
// single-panel paths leave them alone.

import (
	"context"
	"slices"

	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// UseKeeper shares the process's keeper of accounts.
func (j *Jobs) UseKeeper(k *legs.Keeper) { j.legs = k }

// onPanelNow is what one sync of a panel is about: the services that live only
// there, and whether accounts of services with several panels are on it.
func (j *Jobs) onPanelNow(ctx context.Context, panelID int) (single []store.Service, extra bool, err error) {
	all, err := j.st.ServicesOnPanel(ctx, panelID)
	if err != nil {
		return nil, false, err
	}
	accounts, err := j.st.AccountsOnPanel(ctx, panelID)
	if err != nil {
		return nil, false, err
	}
	multi, err := j.st.MultiServices(ctx)
	if err != nil {
		return nil, false, err
	}
	all = slices.DeleteFunc(all, func(v store.Service) bool { return multi[v.ID] })
	return all, len(accounts) > 0, nil
}

// follow brings the accounts of a service to what was just recorded; what a
// panel does not take now, the sweep tries again.
func (j *Jobs) follow(ctx context.Context, id int64, shared bool) {
	if !shared {
		return
	}
	if err := j.legs.Apply(ctx, id, true); err != nil {
		j.log.Warn("jobs: accounts", "service", id, "err", err)
	}
}
