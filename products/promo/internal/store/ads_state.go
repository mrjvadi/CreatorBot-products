package store

import (
	"context"
	"fmt"

	"github.com/mrjvadi/products/promo/internal/ads"
)

// ChangeState applies a state action if the ad is still at version (B7). The
// rule is ads.Apply; it is judged on the locked row, so two editors cannot
// both win. ads.ErrBadTransition / ads.ErrExpired are its refusals.
func (s *Store) ChangeState(ctx context.Context, id int32, version int64, act ads.Action, nowMs int64) (ads.Ad, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ads.Ad{}, wrap("change ad state", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	cur, err := scanAd(tx.QueryRow(ctx, `select `+adCols+` from ads where id = $1 and archived_at is null for update`, id))
	if err != nil {
		return ads.Ad{}, wrap("ad", err)
	}
	if cur.Version != version {
		return ads.Ad{}, ErrStale
	}
	next, reason, err := ads.Apply(cur.State, act, cur.EndsMs, nowMs)
	if err != nil {
		return ads.Ad{}, err
	}
	if _, err := tx.Exec(ctx, `update ads set state=$2, ended_reason=$3, version=version+1, updated_at=now(),
		ended_at = case when $2 = 'ended' then now() else ended_at end where id=$1`, id, string(next), string(reason)); err != nil {
		return ads.Ad{}, wrap("change ad state", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return ads.Ad{}, wrap("change ad state", err)
	}
	return s.Ad(ctx, id)
}

// DeleteAd archives an ad that never ran or is over; a running or paused ad
// must be ended first so its buttons leave the bots through the normal path.
// Its counts and report stay.
func (s *Store) DeleteAd(ctx context.Context, id int32) error {
	tag, err := s.pool.Exec(ctx, `update ads set archived_at = now() where id = $1 and state in ('draft', 'ended') and archived_at is null`, id)
	if err != nil {
		return wrap("delete ad", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Ad(ctx, id); err != nil {
			return err
		}
		return fmt.Errorf("delete ad: %w: end it first", ErrInvalid)
	}
	return nil
}

// EndExpired ends every running or paused ad whose end date has passed and
// returns them. Each ad ends once, however many callers race.
func (s *Store) EndExpired(ctx context.Context, nowMs int64) ([]int32, error) {
	rows, err := s.pool.Query(ctx, `update ads set state='ended', ended_reason='date', ended_at=now(), version=version+1, updated_at=now()
		where state in ('active','paused') and ends_ms > 0 and ends_ms <= $1 returning id`, nowMs)
	if err != nil {
		return nil, wrap("end expired ads", err)
	}
	defer rows.Close()
	var out []int32
	for rows.Next() {
		var id int32
		if err := rows.Scan(&id); err != nil {
			return nil, wrap("end expired ads", err)
		}
		out = append(out, id)
	}
	return out, wrap("end expired ads", rows.Err())
}

// EndIfJoinsReached ends the ad when it is running, has a stop_after_joins and
// its counted joins have reached it. It reports true for exactly one caller
// however many ask at once, so the owner is told once (B5).
func (s *Store) EndIfJoinsReached(ctx context.Context, id int32) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update ads set state='ended', ended_reason='joins', ended_at=now(), version=version+1, updated_at=now()
		where id = $1 and state = 'active' and stop_after_joins > 0
		and (select coalesce(sum(joined), 0) from ad_daily_joins j where j.ad_id = ads.id) >= stop_after_joins`, id)
	if err != nil {
		return false, wrap("end ad by joins", err)
	}
	return tag.RowsAffected() == 1, nil
}

// EndIfViewsReached ends the ad when it is running, has a stop_after_views and
// that many people were reported as having seen it. It reports true for
// exactly one caller. ended_reason stays one the released binary knows.
func (s *Store) EndIfViewsReached(ctx context.Context, id int32) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update ads set state='ended', ended_reason='manual', views_reached=true, ended_at=now(),
		version=version+1, updated_at=now()
		where id = $1 and state = 'active' and stop_after_views > 0 and coalesce((select r.viewers from report_runs r
			where r.subject = 'ad:' || ads.id order by r.started_at desc limit 1), 0) >= stop_after_views`, id)
	if err != nil {
		return false, wrap("end ad by views", err)
	}
	return tag.RowsAffected() == 1, nil
}
