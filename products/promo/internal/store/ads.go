package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/promo/internal/ads"
)

var (
	// ErrStale: someone saved the ad after the editor read it (B7).
	ErrStale = errors.New("store: the ad changed since it was read")
	// ErrEnded: an ended ad is history and cannot be edited.
	ErrEnded = errors.New("store: the ad has ended")
)

const adCols = `id, chat_id, title, url, label, style, mandatory, target_kind, windows, starts_ms, ends_ms,
	priority, stop_after_joins, stop_after_views, state, case when views_reached then 'views' else ended_reason end, version, created_by`

func scanAd(r pgx.Row) (ads.Ad, error) {
	var (
		a       ads.Ad
		raw     []byte
		style   string
		kind    string
		state   string
		reason  string
		windows []linkv1.Window
	)
	err := r.Scan(&a.ID, &a.ChatID, &a.Title, &a.URL, &a.Label, &style, &a.Mandatory, &kind, &raw, &a.StartsMs, &a.EndsMs,
		&a.Priority, &a.StopAfterJoins, &a.StopAfterViews, &state, &reason, &a.Version, &a.CreatedBy)
	if err != nil {
		return a, err
	}
	if err := json.Unmarshal(raw, &windows); err != nil {
		return a, fmt.Errorf("windows of ad %d: %w", a.ID, err)
	}
	a.Style, a.Target.Kind, a.State, a.EndedReason, a.Windows = ads.Style(style), ads.TargetKind(kind), ads.State(state), ads.EndReason(reason), windows
	a.Target.Tags, a.Target.Bots = []int32{}, []string{}
	return a, nil
}

// CreateAd stores a new ad as a draft. The spec must be normalized.
func (s *Store) CreateAd(ctx context.Context, spec ads.Spec, by int64) (ads.Ad, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ads.Ad{}, wrap("create ad", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int32
	err = tx.QueryRow(ctx, `insert into ads (chat_id, title, url, label, style, mandatory, target_kind, windows, starts_ms, ends_ms,
		priority, stop_after_joins, stop_after_views, created_by) values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) returning id`,
		spec.ChatID, spec.Title, spec.URL, spec.Label, string(spec.Style), spec.Mandatory, string(spec.Target.Kind),
		windowsJSON(spec.Windows), spec.StartsMs, spec.EndsMs, spec.Priority, spec.StopAfterJoins, spec.StopAfterViews, by).Scan(&id)
	if err != nil {
		return ads.Ad{}, wrap("create ad", err)
	}
	if err := putTargets(ctx, tx, id, spec.Target); err != nil {
		return ads.Ad{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ads.Ad{}, wrap("create ad", err)
	}
	return s.Ad(ctx, id)
}

func windowsJSON(ws []linkv1.Window) []byte {
	if ws == nil {
		ws = []linkv1.Window{}
	}
	b, _ := json.Marshal(ws) // a slice of plain integers cannot fail
	return b
}

// putTargets replaces the ad's targets. A tag that does not exist is ErrInvalid.
func putTargets(ctx context.Context, tx pgx.Tx, id int32, t ads.Target) error {
	if _, err := tx.Exec(ctx, `delete from ad_targets where ad_id = $1`, id); err != nil {
		return wrap("ad targets", err)
	}
	if len(t.Tags) > 0 {
		var n int
		if err := tx.QueryRow(ctx, `select count(*) from tags where id = any($1)`, t.Tags).Scan(&n); err != nil {
			return wrap("ad targets", err)
		}
		if n != len(t.Tags) {
			return fmt.Errorf("ad targets: %w: a tag does not exist", ErrInvalid)
		}
		if _, err := tx.Exec(ctx, `insert into ad_targets (ad_id, kind, tag_id) select $1, 'tag', unnest($2::int[])`, id, t.Tags); err != nil {
			return wrap("ad targets", err)
		}
	}
	if len(t.Bots) > 0 {
		if _, err := tx.Exec(ctx, `insert into ad_targets (ad_id, kind, bot) select $1, 'bot', unnest($2::text[])`, id, t.Bots); err != nil {
			return wrap("ad targets", err)
		}
	}
	return nil
}

// Ad returns one ad with its targets.
func (s *Store) Ad(ctx context.Context, id int32) (ads.Ad, error) {
	a, err := scanAd(s.pool.QueryRow(ctx, `select `+adCols+` from ads where id = $1 and archived_at is null`, id))
	if err != nil {
		return a, wrap("ad", err)
	}
	m, err := s.targets(ctx, []int32{id})
	if err != nil {
		return a, err
	}
	a.Target = withTargets(a.Target, m[id])
	return a, nil
}

// Ads lists ads, newest first; with states, only those in one of them.
func (s *Store) Ads(ctx context.Context, states ...ads.State) ([]ads.Ad, error) {
	names := make([]string, 0, len(states))
	for _, st := range states {
		names = append(names, string(st))
	}
	rows, err := s.pool.Query(ctx, `select `+adCols+` from ads
		where archived_at is null and (cardinality($1::text[]) = 0 or state = any($1)) order by id desc`, names)
	if err != nil {
		return nil, wrap("ads", err)
	}
	defer rows.Close()
	var out []ads.Ad
	for rows.Next() {
		a, err := scanAd(rows)
		if err != nil {
			return nil, wrap("ads", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, wrap("ads", err)
	}
	return out, s.fillTargets(ctx, out)
}

type targetRows struct {
	tags []int32
	bots []string
}

func withTargets(t ads.Target, r targetRows) ads.Target {
	if r.tags != nil {
		t.Tags = r.tags
	}
	if r.bots != nil {
		t.Bots = r.bots
	}
	return t
}

func (s *Store) fillTargets(ctx context.Context, list []ads.Ad) error {
	if len(list) == 0 {
		return nil
	}
	ids := make([]int32, len(list))
	for i, a := range list {
		ids[i] = a.ID
	}
	m, err := s.targets(ctx, ids)
	if err != nil {
		return err
	}
	for i := range list {
		list[i].Target = withTargets(list[i].Target, m[list[i].ID])
	}
	return nil
}

func (s *Store) targets(ctx context.Context, ids []int32) (map[int32]targetRows, error) {
	rows, err := s.pool.Query(ctx, `select ad_id, kind, coalesce(tag_id, 0), coalesce(bot, '') from ad_targets
		where ad_id = any($1) order by ad_id, tag_id, bot`, ids)
	if err != nil {
		return nil, wrap("ad targets", err)
	}
	defer rows.Close()
	out := map[int32]targetRows{}
	for rows.Next() {
		var (
			id, tag   int32
			kind, bot string
		)
		if err := rows.Scan(&id, &kind, &tag, &bot); err != nil {
			return nil, wrap("ad targets", err)
		}
		r := out[id]
		if kind == "tag" {
			r.tags = append(r.tags, tag)
		} else {
			r.bots = append(r.bots, bot)
		}
		out[id] = r
	}
	return out, wrap("ad targets", rows.Err())
}

// UpdateAd saves the editor's spec if the ad is still at version (B7). The
// ad's state is not touched. ErrStale: another save came first; ErrEnded: the
// ad is history; ErrNotFound: no such ad.
func (s *Store) UpdateAd(ctx context.Context, id int32, version int64, spec ads.Spec) (ads.Ad, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ads.Ad{}, wrap("update ad", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `update ads set chat_id=$3, title=$4, url=$5, label=$6, style=$7, mandatory=$8, target_kind=$9,
		windows=$10, starts_ms=$11, ends_ms=$12, priority=$13, stop_after_joins=$14, stop_after_views=$15, version=version+1, updated_at=now()
		where id=$1 and version=$2 and state <> 'ended' and archived_at is null`,
		id, version, spec.ChatID, spec.Title, spec.URL, spec.Label, string(spec.Style), spec.Mandatory, string(spec.Target.Kind),
		windowsJSON(spec.Windows), spec.StartsMs, spec.EndsMs, spec.Priority, spec.StopAfterJoins, spec.StopAfterViews)
	if err != nil {
		return ads.Ad{}, wrap("update ad", err)
	}
	if tag.RowsAffected() == 0 {
		return ads.Ad{}, s.whyNotChanged(ctx, tx, id)
	}
	if err := putTargets(ctx, tx, id, spec.Target); err != nil {
		return ads.Ad{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return ads.Ad{}, wrap("update ad", err)
	}
	return s.Ad(ctx, id)
}

// whyNotChanged tells a missing ad, an ended one and a stale version apart.
func (s *Store) whyNotChanged(ctx context.Context, tx pgx.Tx, id int32) error {
	var state string
	if err := tx.QueryRow(ctx, `select state from ads where id = $1 and archived_at is null`, id).Scan(&state); err != nil {
		return wrap("ad", err)
	}
	if state == string(ads.Ended) {
		return ErrEnded
	}
	return ErrStale
}
