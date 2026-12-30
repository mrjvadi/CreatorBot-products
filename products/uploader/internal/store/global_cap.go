package store

import (
	"context"
	"errors"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// ErrCapReached reports that a code has already been delivered as many times
// as its total cap allows (D-12, "the first 100 people").
var ErrCapReached = errors.New("store: this code has reached its total delivery cap")

// CodeDeliveries counts every delivery of a code, to anyone.
func (s *Store) CodeDeliveries(ctx context.Context, id code.ID) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from deliveries where code_id = $1`, string(id)).Scan(&n)
	return n, wrap("count code deliveries", err)
}

// ReserveDelivery takes one place under the code's total cap and records it
// as a delivery row with no messages yet. It returns ErrCapReached when the
// cap is already used up.
//
// Race safety: the code row is locked FOR UPDATE for the length of the
// transaction, so two users racing for the last place are serialised. The
// first counts, sees room and inserts; the second waits on the lock, then
// counts and sees the first's row. Counting before the send and releasing on
// failure (ReleaseDelivery) means a place is never granted twice, and a failed
// send does not eat one.
//
// The cap is read under the lock rather than taken from the caller's copy of
// the code, so a cap an admin has just changed applies to this delivery.
func (s *Store) ReserveDelivery(ctx context.Context, id code.ID, telegramID int64) (int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, wrap("reserve delivery", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var cap *int
	if err := tx.QueryRow(ctx, `select max_total_deliveries from codes where id = $1 for update`, string(id)).Scan(&cap); err != nil {
		return 0, wrap("reserve delivery", err)
	}
	if cap != nil {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from deliveries where code_id = $1`, string(id)).Scan(&n); err != nil {
			return 0, wrap("reserve delivery", err)
		}
		if n >= *cap {
			return 0, ErrCapReached
		}
	}
	var did int64
	if err := tx.QueryRow(ctx, `
		insert into deliveries (code_id, telegram_id) values ($1, $2) returning id`, string(id), telegramID).Scan(&did); err != nil {
		return 0, wrap("reserve delivery", err)
	}
	return did, wrap("reserve delivery", tx.Commit(ctx))
}

// ReleaseDelivery gives a reserved place back: the send failed, so nothing was
// delivered.
func (s *Store) ReleaseDelivery(ctx context.Context, deliveryID int64) error {
	_, err := s.pool.Exec(ctx, `delete from deliveries where id = $1`, deliveryID)
	return wrap("release delivery", err)
}

// SetDeliveryMessages records the messages a reserved delivery sent, so
// auto-delete can find them.
func (s *Store) SetDeliveryMessages(ctx context.Context, deliveryID int64, messageIDs []int64) error {
	if messageIDs == nil {
		messageIDs = []int64{}
	}
	_, err := s.pool.Exec(ctx, `update deliveries set message_ids = $2 where id = $1`, deliveryID, messageIDs)
	return wrap("record delivery messages", err)
}
