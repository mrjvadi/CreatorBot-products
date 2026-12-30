package reports

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/runreport"
)

// adEnd is why the run of an ad is over.
func adEnd(state, reason string, removed, views bool) string {
	switch {
	case state == "ended" && views:
		return runreport.EndViewers
	case state == "ended" && reason == "date":
		return runreport.EndTime
	case state == "ended" && reason == "joins":
		return runreport.EndMembers
	case state == "ended":
		return runreport.EndManual
	case removed:
		return runreport.EndRemoved
	}
	return ""
}

func msTime(ms int64) *time.Time {
	if ms == 0 {
		return nil
	}
	t := time.UnixMilli(ms)
	return &t
}

// adRuns is one run for every ad that ever ran, also one removed since.
func (x *Reports) adRuns(ctx context.Context) ([]run, error) {
	rows, err := x.pool.Query(ctx, `select a.id, a.title, a.url, a.state, a.ended_reason, a.removed, a.stop_after_joins,
			a.stop_after_views, a.views_reached, a.starts_ms, a.ends_ms, a.created_at, coalesce((select sum(joined) from ad_daily_joins j where j.ad_id = a.id), 0)::int
		from (select id, title, url, state, ended_reason, archived_at is not null as removed, stop_after_joins, stop_after_views, views_reached, starts_ms, ends_ms, created_at
				from ads where state <> 'draft'
			union all select h.ad_id, h.data ->> 'title', h.data ->> 'url', h.data ->> 'state', h.data ->> 'ended_reason', true,
				(h.data ->> 'stop_after_joins')::int,
				coalesce((h.data ->> 'stop_after_views')::int, 0), coalesce((h.data ->> 'views_reached')::boolean, false), (h.data ->> 'starts_ms')::bigint, (h.data ->> 'ends_ms')::bigint,
				(h.data ->> 'created_at')::timestamptz from ad_history h where h.data ->> 'state' <> 'draft') a order by a.id`)
	if err != nil {
		return nil, pgstore.Wrap("report ads", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (run, error) {
		var (
			adID, stop, joined     int
			views                  int
			title, url, state, why string
			removed, seen          bool
			starts, ends           int64
			created                time.Time
		)
		err := r.Scan(&adID, &title, &url, &state, &why, &removed, &stop, &views, &seen, &starts, &ends, &created, &joined)
		return run{subject: subject(kindAd, int64(adID)), label: title, detail: url, since: created, members: joined,
			limits: runreport.Limits{MaxMembers: stop, MaxViewers: views, StartAt: msTime(starts), EndAt: msTime(ends)}, end: adEnd(state, why, removed, seen)}, err
	})
}

// botRuns is one run for every (ad, bot) with a named link: a sub-report.
func (x *Reports) botRuns(ctx context.Context, ads map[string]run) ([]run, error) {
	names, err := x.bots(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := x.pool.Query(ctx, `select i.ad_id, n.num, i.bot, i.url, i.created_at,
			coalesce((select sum(joined) from ad_daily_joins j where j.ad_id = i.ad_id and j.bot = i.bot), 0)::int
		from ad_invites i join bot_nums n on n.bot = i.bot order by i.ad_id, n.num`)
	if err != nil {
		return nil, pgstore.Wrap("report bots", err)
	}
	defer rows.Close()
	var out []run
	for rows.Next() {
		var (
			adID, num, joined int
			bot, url          string
			created           time.Time
		)
		if err := rows.Scan(&adID, &num, &bot, &url, &created, &joined); err != nil {
			return nil, pgstore.Wrap("report bots", err)
		}
		ad, ok := ads[subject(kindAd, int64(adID))]
		if !ok {
			continue
		}
		name := names[bot]
		if name == "" {
			name = bot[:8]
		}
		out = append(out, run{subject: subject(kindAdBot, int64(adID), int64(num)), label: ad.label + " — " + name,
			detail: url, since: created, members: joined, end: ad.end})
	}
	return out, pgstore.Wrap("report bots", rows.Err())
}

func (x *Reports) syncAds(ctx context.Context) error {
	runs, err := x.adRuns(ctx)
	if err != nil {
		return err
	}
	bySubject := make(map[string]run, len(runs))
	for _, w := range runs {
		bySubject[w.subject] = w
	}
	bots, err := x.botRuns(ctx, bySubject)
	if err != nil {
		return err
	}
	return x.putAll(ctx, append(runs, bots...))
}
