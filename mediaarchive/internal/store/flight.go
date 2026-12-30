package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Flight is what BeginFlight decided.
type Flight int

const (
	// FlightGo — the mark is set; make the call.
	FlightGo Flight = iota
	// FlightUncertain — an earlier call of this item never reported back; it
	// may have happened, so it must not be repeated.
	FlightUncertain
)

// BeginFlight records, in a transaction of its own and before Telegram is
// called, which write this item is about to make.
func (s *Store) BeginFlight(ctx context.Context, id int64, step string, now time.Time) (Flight, error) {
	res := FlightGo
	err := s.inTx(ctx, "begin flight", func(tx pgx.Tx) error {
		var cur string
		if err := tx.QueryRow(ctx, `select flight_step from items where id = $1 for update`, id).Scan(&cur); err != nil {
			return err
		}
		if cur != "" {
			res = FlightUncertain
			return nil
		}
		_, err := tx.Exec(ctx, `update items set flight_step = $2, flight_at = $3 where id = $1`, id, step, now)
		return err
	})
	return res, err
}

// ClearFlight removes the mark of a write that certainly did not happen (or
// whose outcome was stored with it).
func (s *Store) ClearFlight(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update items set flight_step = '', flight_at = null where id = $1`, id)
	return wrap("clear flight", err)
}

// MarkUncertain parks an item whose write may have happened. Nothing repeats
// it until a person decides (Requeue).
func (s *Store) MarkUncertain(ctx context.Context, id int64, reason string) error {
	_, err := s.pool.Exec(ctx, `update items set state = 'uncertain', reason = $2, updated_at = now() where id = $1`, id, reason)
	return wrap("mark uncertain", err)
}

// ReadySiblings are the other files of the same post and chat that are ready to
// be forwarded with this one, in part order: not protected, not mid-write.
func (s *Store) ReadySiblings(ctx context.Context, it Item, now time.Time) ([]Item, error) {
	rows, err := s.pool.Query(ctx, `select `+itemCols+` from items where source_id = $1 and post_id = $2 and id <> $3
		and file_chat = $4 and state = 'ready' and step = 'publish' and flight_step = '' and no_forwards = false
		and next_at <= $5 order by part`, it.SourceID, it.PostID, it.ID, it.FileChat, now)
	if err != nil {
		return nil, wrap("ready siblings", err)
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		x, err := scanItem(rows)
		if err != nil {
			return nil, wrap("ready siblings", err)
		}
		out = append(out, x)
	}
	return out, wrap("ready siblings", rows.Err())
}
