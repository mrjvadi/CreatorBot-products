package jobs

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// staleTrialAge is how long a trial may be «being made» before it counts as
// abandoned: far longer than any request that makes one.
const staleTrialAge = 10 * time.Minute

// ExpireHeldOrders cancels unpaid orders that have held a discount code too
// long, so abandoned carts give the code back.
func (j *Jobs) ExpireHeldOrders(ctx context.Context) int {
	n, err := j.st.ExpireDiscountOrders(ctx, sales.DiscountHold)
	if err != nil {
		j.log.Warn("expire held orders", "err", err)
	}
	return n
}

// ReleaseStaleTrials gives back trials abandoned half-made (a crash): the
// account that may exist is removed first, and only then the claim.
func (j *Jobs) ReleaseStaleTrials(ctx context.Context) int {
	claims, err := j.st.StaleTrialClaims(ctx, staleTrialAge)
	if err != nil {
		j.log.Warn("stale trials: list", "err", err)
		return 0
	}
	n := 0
	for _, c := range claims {
		if c.PanelID != 0 && !j.removeAccount(ctx, c) {
			continue
		}
		if err := j.st.ReleaseTrial(ctx, c.ID); err != nil {
			j.log.Warn("stale trials: release", "claim", c.ID, "err", err)
			continue
		}
		n++
	}
	return n
}

// removeAccount deletes a claim's account; false means try again later. A
// claim whose panel is gone has nothing left to delete.
func (j *Jobs) removeAccount(ctx context.Context, c store.TrialClaim) bool {
	if _, err := j.st.Panel(ctx, c.PanelID); errors.Is(err, store.ErrNotFound) {
		return true
	}
	return j.onPanel(ctx, store.Service{PanelID: c.PanelID, Username: c.Username},
		func(d panel.Panel) error { return d.DeleteUser(ctx, c.Username) })
}
