package store

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/mediaarchive/internal/parse"
)

// ErrNoTitle — the title says nothing once tags and numbers are taken out, so
// it cannot name a group.
var ErrNoTitle = errors.New("store: the title does not name anything")

// Group is the head every file of one title shares.
type Group struct {
	Key, Kind, Title string
	Year             int
}

// ReviewGroup is one title waiting for a person with every file under it.
type ReviewGroup struct {
	Group
	Items []Item
}

// UntitledKey groups the files of one post whose title is unknown, so a
// person names them once and not one by one.
func UntitledKey(sourceID, postID int64) string {
	return "u|" + strconv.FormatInt(sourceID, 10) + "|" + strconv.FormatInt(postID, 10)
}

// ReviewGroups lists the review queue by title, newest first, with the number
// of titles and of files waiting.
func (s *Store) ReviewGroups(ctx context.Context, limit, offset int) (groups []ReviewGroup, total, files int, err error) {
	if limit <= 0 {
		limit = 50
	}
	if err = s.pool.QueryRow(ctx, `select count(distinct group_key), count(*) from items where state = 'review'`).Scan(&total, &files); err != nil {
		return nil, 0, 0, wrap("review groups", err)
	}
	rows, err := s.pool.Query(ctx, `select group_key from items where state = 'review' group by group_key
		order by max(id) desc limit $1 offset $2`, limit, offset)
	if err != nil {
		return nil, 0, 0, wrap("review groups", err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, 0, 0, wrap("review groups", err)
	}
	items, err := s.reviewItems(ctx, keys)
	if err != nil {
		return nil, 0, 0, err
	}
	return groupItems(keys, items), total, files, nil
}

// ReviewGroup reads one review group by its key.
func (s *Store) ReviewGroup(ctx context.Context, key string) (ReviewGroup, error) {
	items, err := s.reviewItems(ctx, []string{key})
	if err != nil {
		return ReviewGroup{}, err
	}
	if len(items) == 0 {
		return ReviewGroup{}, ErrNotFound
	}
	return groupItems([]string{key}, items)[0], nil
}

func (s *Store) reviewItems(ctx context.Context, keys []string) ([]Item, error) {
	rows, err := s.pool.Query(ctx, `select `+itemCols+` from items where state = 'review' and group_key = any($1)
		order by season, episode, quality, variant, id`, keys)
	if err != nil {
		return nil, wrap("review items", err)
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		x, err := scanItem(rows)
		if err != nil {
			return nil, wrap("review items", err)
		}
		out = append(out, x)
	}
	return out, wrap("review items", rows.Err())
}

// groupItems files items under their keys, in the order of keys; a group's
// head is what its newest item says.
func groupItems(keys []string, items []Item) []ReviewGroup {
	at := map[string]int{}
	out := make([]ReviewGroup, len(keys))
	for i, k := range keys {
		at[k] = i
		out[i].Key = k
	}
	newest := map[string]int64{}
	for _, it := range items {
		g := &out[at[it.GroupKey]]
		g.Items = append(g.Items, it)
		if it.ID >= newest[it.GroupKey] {
			newest[it.GroupKey] = it.ID
			g.Kind, g.Title, g.Year = it.Kind, it.Title, it.Year
		}
	}
	return out
}

// GroupPatch is what a group fix changes; empty fields stay.
type GroupPatch struct {
	Title, Kind string
	Year        int
	ClearYear   bool
}

// FixGroup renames a whole review group. Season, episode and quality of every
// item stay. The group takes the key its new title gives, so a title equal to
// another group's joins it; merged says that happened.
func (s *Store) FixGroup(ctx context.Context, key string, p GroupPatch) (newKey string, merged bool, err error) {
	err = s.inTx(ctx, "fix group", func(tx pgx.Tx) error {
		g := Group{Key: key}
		if err := tx.QueryRow(ctx, `select kind, title, year from items where state = 'review' and group_key = $1
			order by id desc limit 1`, key).Scan(&g.Kind, &g.Title, &g.Year); err != nil {
			return err
		}
		g = p.apply(g)
		if newKey = parse.GroupKey(g.Kind, g.Title, g.Year); newKey == "" {
			return ErrNoTitle
		}
		if newKey != key {
			if err := tx.QueryRow(ctx, `select exists (select 1 from items where state = 'review' and group_key = $1)
				or exists (select 1 from assets where group_key = $1)`, newKey).Scan(&merged); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `update items set kind = $2, title = $3, year = $4, group_key = $5, confidence = 100,
			updated_at = now() where state = 'review' and group_key = $1`, key, g.Kind, g.Title, g.Year, newKey)
		return err
	})
	return newKey, merged, err
}

func (p GroupPatch) apply(g Group) Group {
	if p.Title != "" {
		g.Title = strings.TrimSpace(p.Title)
	}
	if p.Kind != "" {
		g.Kind = p.Kind
	}
	if p.Year > 0 {
		g.Year = p.Year
	}
	if p.ClearYear {
		g.Year = 0
	}
	return g
}

// DecideGroup approves (ready to publish) or rejects the review items of a
// group: the listed ones, or all. Items not in review, or not in the group,
// are left alone and not counted.
func (s *Store) DecideGroup(ctx context.Context, key string, ids []int64, all, approve bool) (int, error) {
	state, step := StateRejected, "review"
	if approve {
		state, step = StateReady, "publish"
	}
	tag, err := s.pool.Exec(ctx, `update items set state = $3, step = $4, reason = '', next_at = now(), updated_at = now()
		where state = 'review' and group_key = $1 and ($2 or id = any($5))`, key, all, state, step, ids)
	return int(tag.RowsAffected()), wrap("decide group", err)
}

// AssetGroup is one title of the catalog with its assets.
type AssetGroup struct {
	Group
	Assets []Asset
}

// AssetGroups lists the catalog by title, the most recently changed first.
func (s *Store) AssetGroups(ctx context.Context, query, state string, limit, offset int) ([]AssetGroup, int, error) {
	if limit <= 0 {
		limit = 50
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
	where := `($1 = '%%' or title ilike $1) and ($2 = '' or state = $2) and group_key <> ''`
	var total int
	if err := s.pool.QueryRow(ctx, `select count(distinct group_key) from assets where `+where, like, state).Scan(&total); err != nil {
		return nil, 0, wrap("asset groups", err)
	}
	rows, err := s.pool.Query(ctx, `select group_key from assets where `+where+` group by group_key
		order by max(cursor) desc limit $3 offset $4`, like, state, limit, offset)
	if err != nil {
		return nil, 0, wrap("asset groups", err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, 0, wrap("asset groups", err)
	}
	groups, err := s.groupAssets(ctx, keys, state)
	return groups, total, err
}

func (s *Store) groupAssets(ctx context.Context, keys []string, state string) ([]AssetGroup, error) {
	rows, err := s.pool.Query(ctx, `select `+assetCols+` from assets where group_key = any($1) and ($2 = '' or state = $2)
		order by season, episode, quality, variant, cursor`, keys, state)
	if err != nil {
		return nil, wrap("group assets", err)
	}
	defer rows.Close()
	at := map[string]int{}
	out := make([]AssetGroup, len(keys))
	for i, k := range keys {
		at[k] = i
		out[i].Key = k
	}
	newest := map[string]int64{}
	for rows.Next() {
		a, err := scanAsset(rows)
		if err != nil {
			return nil, wrap("group assets", err)
		}
		g := &out[at[a.GroupKey]]
		g.Assets = append(g.Assets, a)
		if a.Cursor >= newest[a.GroupKey] {
			newest[a.GroupKey] = a.Cursor
			g.Kind, g.Title, g.Year = a.Kind, a.Title, a.Year
		}
	}
	return out, wrap("group assets", rows.Err())
}

// HasEpisode says whether a file of this title, season and episode is already
// archived or on its way (and in this quality, when one is given).
func (s *Store) HasEpisode(ctx context.Context, groupKey string, season, episode int, quality string) (bool, error) {
	var has bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from items where group_key = $1 and season = $2 and episode = $3
		and ($4 = '' or quality = $4)
		and state in ('queued', 'fetching', 'ready', 'review', 'published', 'uncertain', 'protected'))`,
		groupKey, season, episode, quality).Scan(&has)
	return has, wrap("has episode", err)
}
