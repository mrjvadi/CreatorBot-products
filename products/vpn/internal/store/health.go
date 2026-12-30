package store

import (
	"context"
	"time"
)

// HealthResult is the outcome of one check.
type HealthResult struct {
	Healthy bool
	// ErrClass is the failure class (auth, unavailable, rejected, out_of_stock,
	// config, other); "" when healthy. Never a message from the panel.
	ErrClass   string
	FailStreak int
	At         time.Time
	NextAt     time.Time
}

// SetHealth records a check.
func (s *Store) SetHealth(ctx context.Context, id int, r HealthResult) error {
	state := HealthUnhealthy
	if r.Healthy {
		state = HealthHealthy
	}
	_, err := s.pool.Exec(ctx, `update panels set health=$2, health_error=$3, fail_streak=$4, health_checked_at=$5, next_check_at=$6
		where id = $1`, id, state, r.ErrClass, r.FailStreak, r.At, r.NextAt)
	return wrap("set health", err)
}

// PostponeCheck moves a panel's next check without recording one: it could
// not be asked, which says nothing about the panel.
func (s *Store) PostponeCheck(ctx context.Context, id int, next time.Time) error {
	_, err := s.pool.Exec(ctx, `update panels set next_check_at = $2 where id = $1`, id, next)
	return wrap("postpone check", err)
}

// DuePanels lists the enabled panels whose next check is due.
func (s *Store) DuePanels(ctx context.Context, now time.Time) ([]Panel, error) {
	return s.queryPanels(ctx, "due panels", `select `+panelCols+` from panels
		where enabled and (next_check_at is null or next_check_at <= $1) order by id`, now)
}

// SellablePanels lists the panels of a location that may be sold from right
// now: enabled AND healthy on the last check (V1). A panel never checked, or
// whose last check failed, is not on the list.
func (s *Store) SellablePanels(ctx context.Context, locationID int) ([]Panel, error) {
	return s.queryPanels(ctx, "sellable panels", `select `+prefixed("p", panelCols)+` from panels p
		join location_panels lp on lp.instance_id = p.instance_id and lp.panel_id = p.id
		where lp.location_id = $1 and p.enabled and p.health = 'healthy' order by p.id`, locationID)
}
