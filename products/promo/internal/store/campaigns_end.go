package store

import (
	"context"
	"fmt"
	"time"
)

// EndExpiredCampaigns ends every running or paused campaign whose end date has
// passed or whose sends are all made, once each, and returns their ids.
func (s *Store) EndExpiredCampaigns(ctx context.Context, now time.Time) ([]int32, error) {
	rows, err := s.pool.Query(ctx, `update campaigns c set state = 'ended', version = version + 1, updated_at = now(),
		ended_reason = case when end_at <= $1 then 'date' else 'manual' end,
		count_reached = end_at is null or end_at > $1
		where state in ('running', 'paused') and (end_at <= $1 or $2 and max_sends > 0
			and (select count(*) from banner_posts p where p.campaign_id = c.id and p.state in ('done', 'cut')) >= max_sends
			and not exists (select 1 from reservations r where r.campaign_id = c.id and r.state in ('planned', 'live')))
		returning id`, now, s.capped(ctx))
	if err != nil {
		return nil, wrap("end expired campaigns", err)
	}
	defer rows.Close()
	var out []int32
	for rows.Next() {
		var id int32
		if err := rows.Scan(&id); err != nil {
			return nil, wrap("end expired campaigns", err)
		}
		out = append(out, id)
	}
	return out, wrap("end expired campaigns", rows.Err())
}

// DeleteCampaign archives a campaign that never ran or is over and shows
// nothing now: it leaves the lists, its report stays.
func (s *Store) DeleteCampaign(ctx context.Context, id int32) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("delete campaign", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `update campaigns c set archived_at = now() where c.id = $1 and c.archived_at is null
		and c.state in ('draft', 'ended') and not exists (select 1 from reservations r where r.campaign_id = c.id and r.state = 'live')`, id)
	if err != nil {
		return wrap("delete campaign", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Campaign(ctx, id); err != nil {
			return err
		}
		return fmt.Errorf("delete campaign: %w: end it first", ErrInvalid)
	}
	if err := cancelPlanned(ctx, tx, id); err != nil {
		return err
	}
	return wrap("delete campaign", tx.Commit(ctx))
}
