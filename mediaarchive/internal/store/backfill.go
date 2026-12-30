package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/mediaarchive/internal/parse"
)

// BackfillGroups gives the rows from before groups existed their keys. It is
// safe to run at every start: rows that have one are not touched.
func (s *Store) BackfillGroups(ctx context.Context) error {
	if err := s.backfillItems(ctx); err != nil {
		return err
	}
	return s.backfillAssets(ctx)
}

func (s *Store) backfillItems(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `select id, kind, title, year from items where group_key = '' and title <> '' limit 5000`)
	if err != nil {
		return wrap("backfill items", err)
	}
	type row struct {
		id          int64
		kind, title string
		year        int
	}
	todo, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.id, &x.kind, &x.title, &x.year)
	})
	if err != nil {
		return wrap("backfill items", err)
	}
	for _, x := range todo {
		key := parse.GroupKey(x.kind, x.title, x.year)
		if _, err := s.pool.Exec(ctx, `update items set group_key = $2 where id = $1`, x.id, key); err != nil {
			return wrap("backfill items", err)
		}
	}
	if _, err := s.pool.Exec(ctx, `update items set group_key = 'u|' || source_id || '|' || post_id
		where group_key = '' and title = '' and state = 'review'`); err != nil {
		return wrap("backfill items", err)
	}
	if len(todo) == 5000 {
		return s.backfillItems(ctx)
	}
	return nil
}

func (s *Store) backfillAssets(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `select asset, kind, title, year, season, episode, quality, variant from assets where group_key = ''`)
	if err != nil {
		return wrap("backfill assets", err)
	}
	type row struct {
		asset, kind, title, quality, variant string
		year, season, episode                int
	}
	todo, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		return x, r.Scan(&x.asset, &x.kind, &x.title, &x.year, &x.season, &x.episode, &x.quality, &x.variant)
	})
	if err != nil {
		return wrap("backfill assets", err)
	}
	for _, x := range todo {
		m := parse.Meta{Kind: x.kind, Title: x.title, Year: x.year, Season: x.season, Episode: x.episode, Quality: x.quality, Variant: x.variant}
		if _, err := s.pool.Exec(ctx, `update assets set group_key = $2, dedupe_key = $3 where asset = $1`,
			x.asset, parse.GroupKey(x.kind, x.title, x.year), parse.Key(m)); err != nil {
			return wrap("backfill assets", err)
		}
	}
	return nil
}
