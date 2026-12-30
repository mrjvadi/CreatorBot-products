package store

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Asset is one catalog row.
type Asset struct {
	Asset                string
	ItemID               int64
	State, Reason        string
	Kind, Title, Quality string
	Variant              string
	Year, Season         int
	Episode              int
	DedupeKey            string
	Fingerprint          string
	GroupChat            int64
	MessageIDs           []int32
	Caption              string
	Cursor               int64
	GroupKey             string
}

const assetCols = `asset, item_id, state, reason, kind, title, year, season, episode, quality, dedupe_key, fingerprint,
	group_chat, message_ids, caption, cursor, group_key, variant`

func scanAsset(r pgx.Row) (Asset, error) {
	var a Asset
	err := r.Scan(&a.Asset, &a.ItemID, &a.State, &a.Reason, &a.Kind, &a.Title, &a.Year, &a.Season, &a.Episode, &a.Quality,
		&a.DedupeKey, &a.Fingerprint, &a.GroupChat, &a.MessageIDs, &a.Caption, &a.Cursor, &a.GroupKey, &a.Variant)
	return a, err
}

// AssetID is the stable id of the asset made from an item: the same post and
// part give the same id however often history is replayed.
func AssetID(sourceID, postID int64, part int) string {
	if part == 0 {
		return fmt.Sprintf("s%d-%d", sourceID, postID)
	}
	return fmt.Sprintf("s%d-%d-%d", sourceID, postID, part)
}

// FindPublished returns the published asset with this fingerprint or dedupe
// key, if any (fingerprint first: the very same file).
func (s *Store) FindPublished(ctx context.Context, key, fingerprint string) (Asset, bool, error) {
	a, err := scanAsset(s.pool.QueryRow(ctx, `select `+assetCols+` from assets where state = 'published'
		and (($2 <> '' and fingerprint = $2) or ($1 <> '' and dedupe_key = $1))
		order by (fingerprint = $2) desc, cursor limit 1`, key, fingerprint))
	switch {
	case err == nil:
		return a, true, nil
	case errors.Is(err, pgx.ErrNoRows):
		return Asset{}, false, nil
	}
	return Asset{}, false, wrap("find published", err)
}

// PublishArgs is what a forwarded file becomes.
type PublishArgs struct {
	Item      Item
	DedupeKey string
	GroupChat int64
	NewIDs    []int
	Caption   string
}

// Publish stores the asset, takes the next cursor, marks the item published
// and clears its flight mark, in one transaction.
func (s *Store) Publish(ctx context.Context, p PublishArgs) (Asset, error) {
	var out Asset
	ids, err := int32s(p.NewIDs)
	if err != nil {
		return Asset{}, err
	}
	err = s.inTx(ctx, "publish", func(tx pgx.Tx) error {
		cur, err := nextCursor(ctx, tx)
		if err != nil {
			return err
		}
		i := p.Item
		out, err = scanAsset(tx.QueryRow(ctx, `insert into assets (asset, item_id, state, kind, title, year, season, episode,
			quality, dedupe_key, fingerprint, group_chat, message_ids, caption, cursor, group_key, variant)
			values ($1, $2, 'published', $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
			on conflict (asset) do update set updated_at = now()
			returning `+assetCols, AssetID(i.SourceID, i.PostID, i.Part), i.ID, i.Kind, i.Title, i.Year, i.Season, i.Episode,
			i.Quality, p.DedupeKey, i.Fingerprint, p.GroupChat, ids, p.Caption, cur, i.GroupKey, i.Variant))
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update items set state = 'published', step = 'publish', reason = '', flight_step = '',
			flight_at = null, updated_at = now() where id = $1`, i.ID)
		return err
	})
	return out, err
}

func nextCursor(ctx context.Context, tx pgx.Tx) (int64, error) {
	var c int64
	err := tx.QueryRow(ctx, `update counters set value = value + 1 where name = 'catalog_cursor' returning value`).Scan(&c)
	return c, err
}

// Withdraw hides an asset from products. A repeat changes nothing.
func (s *Store) Withdraw(ctx context.Context, asset, reason string) (bool, error) {
	changed := false
	err := s.inTx(ctx, "withdraw", func(tx pgx.Tx) error {
		var st string
		if err := tx.QueryRow(ctx, `select state from assets where asset = $1 for update`, asset).Scan(&st); err != nil {
			return err
		}
		if st == "withdrawn" {
			return nil
		}
		cur, err := nextCursor(ctx, tx)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `update assets set state = 'withdrawn', reason = $2, cursor = $3, updated_at = now() where asset = $1`,
			asset, Cap(reason, 200), cur)
		changed = true
		return err
	})
	return changed, err
}

// Catalog returns up to limit assets after the cursor, in cursor order, and
// whether more follow.
func (s *Store) Catalog(ctx context.Context, since int64, limit int) ([]Asset, bool, error) {
	rows, err := s.pool.Query(ctx, `select `+assetCols+` from assets where cursor > $1 order by cursor limit $2`, since, limit+1)
	if err != nil {
		return nil, false, wrap("catalog", err)
	}
	defer rows.Close()
	var out []Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, false, wrap("catalog", err)
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, false, wrap("catalog", err)
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	return out, more, nil
}

// SearchAssets lists the catalog for the operator; query matches the title.
func (s *Store) SearchAssets(ctx context.Context, query, state string, limit, offset int) ([]Asset, int, error) {
	if limit <= 0 {
		limit = 50
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
	where := `($1 = '%%' or title ilike $1 or asset ilike $1) and ($2 = '' or state = $2)`
	var total int
	if err := s.pool.QueryRow(ctx, `select count(*) from assets where `+where, like, state).Scan(&total); err != nil {
		return nil, 0, wrap("search assets", err)
	}
	rows, err := s.pool.Query(ctx, `select `+assetCols+` from assets where `+where+` order by cursor desc limit $3 offset $4`,
		like, state, limit, offset)
	if err != nil {
		return nil, 0, wrap("search assets", err)
	}
	defer rows.Close()
	var out []Asset
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, 0, wrap("search assets", err)
		}
		out = append(out, a)
	}
	return out, total, wrap("search assets", rows.Err())
}

// AssetStats counts assets per state and reads the newest cursor.
func (s *Store) AssetStats(ctx context.Context) (published, withdrawn int, latest int64, err error) {
	err = s.pool.QueryRow(ctx, `select count(*) filter (where state = 'published'), count(*) filter (where state = 'withdrawn'),
		coalesce(max(cursor), 0) from assets`).Scan(&published, &withdrawn, &latest)
	return published, withdrawn, latest, wrap("asset stats", err)
}

// Now is the database's clock, for tests that need an anchor.
func (s *Store) Now(ctx context.Context) (time.Time, error) {
	var t time.Time
	err := s.pool.QueryRow(ctx, `select now()`).Scan(&t)
	return t, wrap("now", err)
}

// int32s converts message ids, refusing one the column cannot hold.
func int32s(ids []int) ([]int32, error) {
	out := make([]int32, len(ids))
	for i, v := range ids {
		if v <= 0 || v > math.MaxInt32 {
			return nil, fmt.Errorf("store: message id %d is out of range", v)
		}
		out[i] = int32(v) //nolint:gosec // range checked on the line above
	}
	return out, nil
}
