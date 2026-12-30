package store

import (
	"context"
	"time"

	"github.com/mrjvadi/products/promo/internal/jobs"
)

// staleFlight is how long another job's mark is respected before it counts as
// a crash nobody will come back for.
const staleFlight = 10 * time.Minute

// BeginFlight records, in a transaction of its own and before Telegram is
// called, that job is about to create a message for the step. A mark left by
// the same job means it crashed after (maybe) posting: FlightUncertain.
// Another job's recent mark is FlightBusy; an old one is uncertain too.
func (s *Store) BeginFlight(ctx context.Context, id, job int64, step string, now time.Time) (jobs.Flight, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return jobs.FlightGo, wrap("begin flight", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var cur int64
	var curStep string
	var at *time.Time
	if err := tx.QueryRow(ctx, `select flight_job, flight_step, flight_at from reservations where id = $1 for update`, id).Scan(&cur, &curStep, &at); err != nil {
		return jobs.FlightGo, wrap("begin flight", err)
	}
	switch {
	case curStep != "" && cur == job:
		return jobs.FlightUncertain, nil
	case curStep != "" && at != nil && now.Sub(*at) < staleFlight:
		return jobs.FlightBusy, nil
	case curStep != "":
		return jobs.FlightUncertain, nil
	}
	if _, err := tx.Exec(ctx, `update reservations set flight_job = $2, flight_step = $3, flight_at = $4 where id = $1`, id, job, step, now); err != nil {
		return jobs.FlightGo, wrap("begin flight", err)
	}
	return jobs.FlightGo, wrap("begin flight", tx.Commit(ctx))
}

// ClearFlight removes the mark of a step that made no message.
func (s *Store) ClearFlight(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update reservations set flight_job = 0, flight_step = '' where id = $1`, id)
	return wrap("clear flight", err)
}
