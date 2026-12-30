package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/grouping"
)

// Batches of files waiting to be grouped (migration 0027).

// CollectFile adds a file to the admin's collecting batch, starting one if
// there is none, and restarts its window. A message seen before changes
// nothing.
func (s *Store) CollectFile(ctx context.Context, user int64, m tg.Message, due time.Time) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return wrap("collect file", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("collect file", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var seen bool
	if err := tx.QueryRow(ctx, `select exists(select 1 from intake_files where user_id = $1 and message_id = $2)`,
		user, m.MessageID).Scan(&seen); err != nil || seen {
		return wrap("collect file", err)
	}
	var id int64
	err = tx.QueryRow(ctx, `
		insert into intake_batches (user_id, due_at) values ($1, $2)
		on conflict (instance_id, user_id) where state = 'collecting' do update set due_at = excluded.due_at
		returning id`, user, due).Scan(&id)
	if err != nil {
		return wrap("collect file", err)
	}
	if _, err := tx.Exec(ctx, `insert into intake_files (batch_id, user_id, message_id, message)
		values ($1, $2, $3, $4) on conflict do nothing`, id, user, m.MessageID, string(raw)); err != nil {
		return wrap("collect file", err)
	}
	return wrap("collect file", tx.Commit(ctx))
}

// HoldBatches restarts every collecting window, after a restart: files sent
// while the bot was down are still on their way and belong with the others.
func (s *Store) HoldBatches(ctx context.Context, due time.Time) error {
	_, err := s.pool.Exec(ctx, `update intake_batches set due_at = greatest(due_at, $1) where state = 'collecting'`, due)
	return wrap("hold batches", err)
}

const batchColumns = `id, user_id, state, mode, due_at, menu_msg_id`

func (s *Store) batch(ctx context.Context, row pgx.Row) (grouping.Batch, error) {
	var b grouping.Batch
	if err := row.Scan(&b.ID, &b.UserID, &b.State, &b.Choice, &b.DueAt, &b.MenuMsg); err != nil {
		return grouping.Batch{}, err
	}
	rows, err := s.pool.Query(ctx, `select message from intake_files where batch_id = $1 order by message_id`, b.ID)
	if err != nil {
		return grouping.Batch{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var m tg.Message
		if err := rows.Scan(&raw); err != nil {
			return grouping.Batch{}, err
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			return grouping.Batch{}, err
		}
		b.Messages = append(b.Messages, m)
	}
	return b, rows.Err()
}

// Batch reads one batch with its files.
func (s *Store) Batch(ctx context.Context, id int64) (grouping.Batch, error) {
	b, err := s.batch(ctx, s.pool.QueryRow(ctx, `select `+batchColumns+` from intake_batches where id = $1`, id))
	return b, wrap("batch", err)
}

// DueBatch is one batch that needs work: its window closed, its proposal was
// claimed but never shown, or the admin chose and the codes are not made yet.
func (s *Store) DueBatch(ctx context.Context, now time.Time) (grouping.Batch, bool, error) {
	b, err := s.batch(ctx, s.pool.QueryRow(ctx, `select `+batchColumns+` from intake_batches
		where (state = 'collecting' and due_at <= $1)
		   or (state = 'proposed' and menu_msg_id = 0 and due_at <= $1)
		   or (state = 'building' and due_at <= $1)
		order by due_at, id limit 1`, now))
	if errors.Is(err, pgx.ErrNoRows) {
		return grouping.Batch{}, false, nil
	}
	return b, err == nil, wrap("due batch", err)
}

func (s *Store) moveBatch(ctx context.Context, op, sql string, args ...any) error {
	tag, err := s.pool.Exec(ctx, sql, args...)
	if err != nil {
		return wrap(op, err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("store: %s: %w", op, ErrNotFound)
	}
	return nil
}

// CloseBatch ends collecting: later files start a new batch.
func (s *Store) CloseBatch(ctx context.Context, id int64) error {
	return s.moveBatch(ctx, "close batch", `update intake_batches set state = 'proposed'
		where id = $1 and state in ('collecting', 'proposed')`, id)
}

// ShowBatch remembers the message that shows the proposal.
func (s *Store) ShowBatch(ctx context.Context, id, msg int64) error {
	return s.moveBatch(ctx, "show batch", `update intake_batches set menu_msg_id = $2 where id = $1`, id, msg)
}

// DelayBatch postpones a batch's next step.
func (s *Store) DelayBatch(ctx context.Context, id int64, due time.Time) error {
	return s.moveBatch(ctx, "delay batch", `update intake_batches set due_at = $2 where id = $1`, id, due)
}

// ChooseBatch records the admin's choice, once. ErrNotFound: not theirs, or
// already decided.
func (s *Store) ChooseBatch(ctx context.Context, id, user int64, c grouping.Choice, now time.Time) error {
	if !c.Valid() {
		return fmt.Errorf("store: choose batch: %w", ErrInvalid)
	}
	return s.moveBatch(ctx, "choose batch", `update intake_batches set state = 'building', mode = $3, due_at = $4
		where id = $1 and user_id = $2 and state = 'proposed'`, id, user, string(c), now)
}

// DropBatch is «cancel»: nothing is made.
func (s *Store) DropBatch(ctx context.Context, id, user int64) error {
	return s.moveBatch(ctx, "drop batch", `update intake_batches set state = 'cancelled'
		where id = $1 and user_id = $2 and state = 'proposed'`, id, user)
}

// FinishBatch ends a batch and forgets batches that ended over a week ago.
func (s *Store) FinishBatch(ctx context.Context, id int64) error {
	if err := s.moveBatch(ctx, "finish batch", `update intake_batches set state = 'done' where id = $1`, id); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `delete from intake_batches
		where state in ('done', 'cancelled') and created_at < now() - interval '7 days'`)
	return wrap("prune batches", err)
}
