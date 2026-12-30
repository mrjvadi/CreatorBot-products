package store

import (
	"context"
	"time"
)

// Counter kinds.
const (
	KindJoined    = "joined"
	KindLeft      = "left"
	KindRequested = "requested"
)

const dayFormat = "2006-01-02"

// MaxLinkName is Telegram's limit for an invite link's name.
const MaxLinkName = 32

// Bump counts one event on the day of at (UTC), for the channel and, for a
// join through a named invite link, for that link too.
func (s *Store) Bump(ctx context.Context, at time.Time, chatID int64, kind, linkName string) error {
	names := []string{""}
	if r := []rune(linkName); kind == KindJoined && len(r) > 0 {
		if len(r) > MaxLinkName {
			r = r[:MaxLinkName]
		}
		names = append(names, string(r))
	}
	_, err := s.pool.Exec(ctx, `insert into daily_counts (day, chat_id, kind, link_name, n)
		select $1::date, $2, $3, name, 1 from unnest($4::text[]) as name
		on conflict (instance_id, day, chat_id, kind, link_name) do update set n = daily_counts.n + 1`,
		at.UTC().Format(dayFormat), chatID, kind, names)
	return wrap("bump", err)
}

// DayCount is one day of the three counters.
type DayCount struct {
	Day                     string // YYYY-MM-DD
	Joined, Left, Requested int64
}

// Series returns the channel totals of the last days days (today included),
// one entry per day that has counts, oldest first. chatID 0 sums every channel.
func (s *Store) Series(ctx context.Context, chatID int64, days int, now time.Time) ([]DayCount, error) {
	from := now.UTC().AddDate(0, 0, -(days - 1)).Format(dayFormat)
	rows, err := s.pool.Query(ctx, `select day::text,
		coalesce(sum(n) filter (where kind = 'joined'), 0)::bigint,
		coalesce(sum(n) filter (where kind = 'left'), 0)::bigint,
		coalesce(sum(n) filter (where kind = 'requested'), 0)::bigint
		from daily_counts where link_name = '' and day >= $1::date and ($2::bigint = 0 or chat_id = $2)
		group by day order by day`, from, chatID)
	if err != nil {
		return nil, wrap("series", err)
	}
	defer rows.Close()
	var out []DayCount
	for rows.Next() {
		var d DayCount
		if err := rows.Scan(&d.Day, &d.Joined, &d.Left, &d.Requested); err != nil {
			return nil, wrap("series", err)
		}
		out = append(out, d)
	}
	return out, wrap("series", rows.Err())
}

// Today returns today's counters per channel.
func (s *Store) Today(ctx context.Context, now time.Time) (map[int64]DayCount, error) {
	rows, err := s.pool.Query(ctx, `select chat_id, kind, n from daily_counts where link_name = '' and day = $1::date`,
		now.UTC().Format(dayFormat))
	if err != nil {
		return nil, wrap("today", err)
	}
	defer rows.Close()
	out := map[int64]DayCount{}
	for rows.Next() {
		var chat, n int64
		var kind string
		if err := rows.Scan(&chat, &kind, &n); err != nil {
			return nil, wrap("today", err)
		}
		d := out[chat]
		switch kind {
		case KindJoined:
			d.Joined = n
		case KindLeft:
			d.Left = n
		case KindRequested:
			d.Requested = n
		}
		out[chat] = d
	}
	return out, wrap("today", rows.Err())
}

// LinkCount is how many people joined through one named invite link.
type LinkCount struct {
	ChatID int64
	Name   string
	Joined int64
}

// LinkTotals sums joins per invite-link name over the last days days.
func (s *Store) LinkTotals(ctx context.Context, days int, now time.Time) ([]LinkCount, error) {
	from := now.UTC().AddDate(0, 0, -(days - 1)).Format(dayFormat)
	rows, err := s.pool.Query(ctx, `select chat_id, link_name, sum(n)::bigint from daily_counts
		where link_name <> '' and day >= $1::date group by chat_id, link_name order by sum(n) desc, chat_id, link_name`, from)
	if err != nil {
		return nil, wrap("link totals", err)
	}
	defer rows.Close()
	var out []LinkCount
	for rows.Next() {
		var l LinkCount
		if err := rows.Scan(&l.ChatID, &l.Name, &l.Joined); err != nil {
			return nil, wrap("link totals", err)
		}
		out = append(out, l)
	}
	return out, wrap("link totals", rows.Err())
}
