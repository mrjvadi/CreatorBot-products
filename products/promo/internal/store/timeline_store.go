package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/promo/internal/jobs"
)

// TimelineRows lists the sends that start in [from, to), cancelled ones left out.
func (s *Store) TimelineRows(ctx context.Context, from, to time.Time) ([]jobs.TimelineRow, error) {
	rows, err := s.pool.Query(ctx, `select scheduled_at, end_at, state, campaign_id, banner_id, chat_id from reservations
		where scheduled_at >= $1 and scheduled_at < $2 and state <> 'cancelled' order by scheduled_at, id`, from, to)
	if err != nil {
		return nil, wrap("timeline rows", err)
	}
	defer rows.Close()
	var out []jobs.TimelineRow
	for rows.Next() {
		var r jobs.TimelineRow
		if err := rows.Scan(&r.At, &r.End, &r.State, &r.Campaign, &r.Banner, &r.Chat); err != nil {
			return nil, wrap("timeline rows", err)
		}
		out = append(out, r)
	}
	return out, wrap("timeline rows", rows.Err())
}

// Names reads the names of campaigns, banners and channels for the timeline.
func (s *Store) Names(ctx context.Context) (jobs.Names, error) {
	n := jobs.Names{Campaign: map[int32]string{}, Banner: map[int32]string{}, Chat: map[int64]string{}}
	for _, q := range []struct {
		sql  string
		into func(rows pgx.Rows) error
	}{
		{`select id, name from campaigns`, func(r pgx.Rows) error {
			var id int32
			var name string
			err := r.Scan(&id, &name)
			n.Campaign[id] = name
			return err
		}},
		{`select id, name from banners`, func(r pgx.Rows) error {
			var id int32
			var name string
			err := r.Scan(&id, &name)
			n.Banner[id] = name
			return err
		}},
		{`select chat_id, title from channels`, func(r pgx.Rows) error {
			var id int64
			var name string
			err := r.Scan(&id, &name)
			n.Chat[id] = name
			return err
		}},
	} {
		if err := each(ctx, s, q.sql, q.into); err != nil {
			return jobs.Names{}, wrap("names", err)
		}
	}
	return n, nil
}

func each(ctx context.Context, s *Store, sql string, f func(pgx.Rows) error) error {
	rows, err := s.pool.Query(ctx, sql)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

var _ jobs.TimelineStore = (*Store)(nil)
