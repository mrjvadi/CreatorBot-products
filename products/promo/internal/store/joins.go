package store

import (
	"context"
	"time"
)

// DayJoins is what the ممبر said about one (day, ad, bot).
type DayJoins struct {
	Day    string // 2006-01-02, UTC as the ممبر counts
	Ad     int32
	Bot    string
	Joined int
	Left   int
}

// SetJoins stores absolute counts per (day, ad, bot), so asking the ممبر
// again for the same days changes nothing. A name that is no invite of ours
// is ignored.
func (s *Store) SetJoins(ctx context.Context, name, day string, joined, left int) error {
	_, err := s.pool.Exec(ctx, `insert into ad_daily_joins (day, ad_id, bot, joined, left_count)
		select $2::date, ad_id, bot, $3, $4 from ad_invites where name = $1
		on conflict (instance_id, day, ad_id, bot) do update set joined = $3, left_count = $4`, name, day, joined, left)
	return wrap("set joins", err)
}

// InviteNames is the names to ask the ممبر about, of ads that still run or
// ended within the last days (their last counts may still arrive).
func (s *Store) InviteNames(ctx context.Context, since time.Time) ([]string, error) {
	rows, err := s.pool.Query(ctx, `select i.name from ad_invites i join ads a on a.id = i.ad_id
		where a.state in ('active','paused') or a.ended_at >= $1 order by i.name`, since)
	if err != nil {
		return nil, wrap("invite names", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, wrap("invite names", err)
		}
		out = append(out, n)
	}
	return out, wrap("invite names", rows.Err())
}

// JoinSeries is the counts per day, ad and bot of the last days up to now,
// oldest day first.
func (s *Store) JoinSeries(ctx context.Context, days int, now time.Time) ([]DayJoins, error) {
	from := now.UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	rows, err := s.pool.Query(ctx, `select to_char(day, 'YYYY-MM-DD'), ad_id, bot, joined, left_count
		from ad_daily_joins where day >= $1::date order by day, ad_id, bot`, from)
	if err != nil {
		return nil, wrap("join series", err)
	}
	defer rows.Close()
	out := []DayJoins{}
	for rows.Next() {
		var d DayJoins
		if err := rows.Scan(&d.Day, &d.Ad, &d.Bot, &d.Joined, &d.Left); err != nil {
			return nil, wrap("join series", err)
		}
		out = append(out, d)
	}
	return out, wrap("join series", rows.Err())
}

// AdJoinTotals is the joins counted so far per ad.
func (s *Store) AdJoinTotals(ctx context.Context) (map[int32]int, error) {
	rows, err := s.pool.Query(ctx, `select ad_id, sum(joined)::int from ad_daily_joins group by ad_id`)
	if err != nil {
		return nil, wrap("join totals", err)
	}
	defer rows.Close()
	out := map[int32]int{}
	for rows.Next() {
		var id int32
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, wrap("join totals", err)
		}
		out[id] = n
	}
	return out, wrap("join totals", rows.Err())
}
