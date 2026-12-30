package store

import (
	"context"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
)

// InviteLink returns the link stored under (chatID, name), or ErrNotFound.
func (s *Store) InviteLink(ctx context.Context, chatID int64, name string) (string, error) {
	var url string
	err := s.pool.QueryRow(ctx, `select url from invite_links where chat_id = $1 and name = $2`, chatID, name).Scan(&url)
	return url, wrap("invite link", err)
}

// KeepInviteLink stores url under (chatID, name) unless a link is already
// there, and returns the one that is stored: of two callers that made a link
// at the same time, both get the first one.
func (s *Store) KeepInviteLink(ctx context.Context, chatID int64, name, url string) (string, error) {
	var stored string
	err := s.pool.QueryRow(ctx, `with ins as (
			insert into invite_links (chat_id, name, url) values ($1, $2, $3)
			on conflict (instance_id, chat_id, name) do nothing returning url)
		select url from ins union all select url from invite_links where chat_id = $1 and name = $2 limit 1`,
		chatID, name, url).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		// The other insert committed while this statement waited for it, so
		// the statement's own snapshot does not show the row; a new one does.
		return s.InviteLink(ctx, chatID, name)
	}
	return stored, wrap("keep invite link", err)
}

// NameDay is the people who joined through one named link on one UTC day.
type NameDay struct {
	Name, Day string
	Joined    int64
}

// NameCounts returns, per link name and day from fromDay (YYYY-MM-DD) on, how
// many joined through it, summed over channels, ordered by name then day.
// Leaves are not counted per link (a leaving member carries no link), so the
// caller reports them as zero.
func (s *Store) NameCounts(ctx context.Context, names []string, fromDay string) ([]NameDay, error) {
	rows, err := s.pool.Query(ctx, `select link_name, day::text, sum(n)::bigint from daily_counts
		where kind = 'joined' and link_name = any($1) and day >= $2::date group by link_name, day`, names, fromDay)
	if err != nil {
		return nil, wrap("name counts", err)
	}
	defer rows.Close()
	var out []NameDay
	for rows.Next() {
		var d NameDay
		if err := rows.Scan(&d.Name, &d.Day, &d.Joined); err != nil {
			return nil, wrap("name counts", err)
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Day < out[j].Day
	})
	return out, wrap("name counts", rows.Err())
}
