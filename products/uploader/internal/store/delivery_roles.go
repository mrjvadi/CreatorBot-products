package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// DeliveryRecord is what one delivery sent, by role. Files are what auto-delete
// removes; Carriers hold the "send again" button and are never removed.
type DeliveryRecord struct {
	Files       []int64
	Carriers    []int64
	DeleteAfter time.Duration // the delay promised to the user, taken at delivery
	Resend      bool          // the send-again button was on for this delivery
}

func nonNil(ids []int64) []int64 {
	if ids == nil {
		return []int64{} // the columns are NOT NULL and pgx encodes nil as NULL
	}
	return ids
}

// RecordDeliveryRecord is RecordDelivery with message roles and the delay.
func (s *Store) RecordDeliveryRecord(ctx context.Context, codeID code.ID, telegramID int64, r DeliveryRecord) (int64, error) {
	var id int64
	err := s.pool.QueryRow(ctx, `
		insert into deliveries (code_id, telegram_id, message_ids, carrier_ids, delete_after_s, resend)
		values ($1, $2, $3, $4, $5, $6) returning id`,
		string(codeID), telegramID, nonNil(r.Files), nonNil(r.Carriers), int(r.DeleteAfter.Seconds()), r.Resend).Scan(&id)
	return id, wrap("record delivery", err)
}

// SetDeliveryRecord completes a reserved delivery row the same way.
func (s *Store) SetDeliveryRecord(ctx context.Context, deliveryID int64, r DeliveryRecord) error {
	_, err := s.pool.Exec(ctx, `
		update deliveries set message_ids = $2, carrier_ids = $3, delete_after_s = $4, resend = $5
		 where id = $1`, deliveryID, nonNil(r.Files), nonNil(r.Carriers), int(r.DeleteAfter.Seconds()), r.Resend)
	return wrap("record delivery messages", err)
}

// PendingDelete is a delivery whose auto-delete time has come.
//
// The deadline is the delivery time plus the delay recorded at delivery (the
// code's current setting only for rows older than that record), computed on
// the database's clock. It is a row rather than a timer in memory because a
// promise to delete must survive a restart.
type PendingDelete struct {
	DeliveryID int64
	TelegramID int64
	MessageIDs []int64
	Slug       code.Slug
	// NeedsNotice: the send-again button was on but no message of this
	// delivery carries it, and the notice that does was not posted yet.
	NeedsNotice bool
}

const pendingDeleteFrom = `
	  from deliveries d
	  join codes c on c.id = d.code_id
	 where cardinality(d.message_ids) > 0
	   and coalesce(d.delete_after_s, c.auto_delete_after_s) > 0
	   and d.delivered_at + make_interval(secs => coalesce(d.delete_after_s, c.auto_delete_after_s)) <= now()`

// PendingDelete lists deliveries that are due.
func (s *Store) PendingDelete(ctx context.Context, limit int) ([]PendingDelete, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx, `
		select d.id, d.telegram_id, d.message_ids, c.slug,
		       d.resend and cardinality(d.carrier_ids) = 0 and not d.resend_notice_sent`+pendingDeleteFrom+`
		 order by d.delivered_at
		 limit $1`, limit)
	if err != nil {
		return nil, wrap("list pending deletes", err)
	}
	return collectPending(rows)
}

func collectPending(rows pgx.Rows) ([]PendingDelete, error) {
	defer rows.Close()
	var out []PendingDelete
	for rows.Next() {
		var p PendingDelete
		if err := rows.Scan(&p.DeliveryID, &p.TelegramID, &p.MessageIDs, &p.Slug, &p.NeedsNotice); err != nil {
			return nil, wrap("list pending deletes", err)
		}
		out = append(out, p)
	}
	return out, wrap("list pending deletes", rows.Err())
}

// MarkDeleted clears the message ids once they are gone, so the delivery still
// counts toward the limit but is never deleted twice.
func (s *Store) MarkDeleted(ctx context.Context, deliveryID int64) error {
	return s.KeepMessages(ctx, deliveryID, nil)
}

// KeepMessages leaves only the ids that could not be deleted yet, so the next
// sweep retries exactly those.
func (s *Store) KeepMessages(ctx context.Context, deliveryID int64, remaining []int64) error {
	_, err := s.pool.Exec(ctx, `update deliveries set message_ids = $2 where id = $1`, deliveryID, nonNil(remaining))
	return wrap("mark deleted", err)
}

// ClaimResendNotice reports whether the caller may post the one "file deleted"
// notice of this delivery. It is claimed before it is sent, so a crash loses
// the notice rather than posting it twice.
func (s *Store) ClaimResendNotice(ctx context.Context, deliveryID int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		update deliveries set resend_notice_sent = true
		 where id = $1 and resend and not resend_notice_sent and cardinality(carrier_ids) = 0`, deliveryID)
	return tag.RowsAffected() == 1, wrap("claim resend notice", err)
}
