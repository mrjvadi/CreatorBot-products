package reports

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/runreport"
)

func campaignEnd(state, reason string, removed bool) string {
	switch {
	case state == "ended" && reason == "date":
		return runreport.EndTime
	case state == "ended" && reason == "count":
		return runreport.EndSends
	case state == "ended":
		return runreport.EndManual
	case removed:
		return runreport.EndRemoved
	}
	return ""
}

// campaignRuns is one run for every campaign that ran or sent.
func (x *Reports) campaignRuns(ctx context.Context) ([]run, error) {
	rows, err := x.pool.Query(ctx, `select id, name, state, case when count_reached then 'count' else ended_reason end, archived_at is not null, created_at, start_at, end_at
			from campaigns c where state <> 'draft' or exists (select 1 from banner_posts p where p.campaign_id = c.id)
		union all select campaign_id, max(campaign_name), '', '', true, min(scheduled_at), null, null from banner_posts p
			where not exists (select 1 from campaigns c where c.id = p.campaign_id) group by campaign_id
		order by 1`)
	if err != nil {
		return nil, pgstore.Wrap("report campaigns", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (run, error) {
		var (
			campaign         int
			name, state, why string
			removed          bool
			created          time.Time
			startAt, endAt   *time.Time
		)
		err := r.Scan(&campaign, &name, &state, &why, &removed, &created, &startAt, &endAt)
		return run{subject: subject(kindCampaign, int64(campaign)), label: name, since: created,
			limits: runreport.Limits{StartAt: startAt, EndAt: endAt}, end: campaignEnd(state, why, removed)}, err
	})
}

// bannerRuns is one run for every banner that was sent and one for every
// channel it was sent to.
func (x *Reports) bannerRuns(ctx context.Context) ([]run, error) {
	rows, err := x.pool.Query(ctx, `with p as (select banner_id, chat_id, banner_name, chat_title, scheduled_at from banner_posts),
		live as (select id from banners where archived_at is null)
		select banner_id, 0::bigint, (array_agg(banner_name order by scheduled_at desc))[1], '', min(scheduled_at),
			banner_id not in (select id from live) from p group by banner_id
		union all select banner_id, chat_id, (array_agg(banner_name order by scheduled_at desc))[1],
			(array_agg(chat_title order by scheduled_at desc))[1], min(scheduled_at), banner_id not in (select id from live)
			from p group by banner_id, chat_id
		order by 1, 2`)
	if err != nil {
		return nil, pgstore.Wrap("report banners", err)
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (run, error) {
		var (
			banner      int
			chat        int64
			name, title string
			since       time.Time
			removed     bool
		)
		err := r.Scan(&banner, &chat, &name, &title, &since, &removed)
		w := run{subject: subject(kindBanner, int64(banner)), label: name, since: since}
		if chat != 0 {
			w.subject, w.label, w.detail = subject(kindPost, int64(banner), chat), name+" — "+title, title
		}
		if removed {
			w.end = runreport.EndRemoved
		}
		return w, err
	})
}

func (x *Reports) syncBanners(ctx context.Context) error {
	campaigns, err := x.campaignRuns(ctx)
	if err != nil {
		return err
	}
	banners, err := x.bannerRuns(ctx)
	if err != nil {
		return err
	}
	if err := x.putAll(ctx, append(campaigns, banners...)); err != nil {
		return err
	}
	// The channels the bot was last seen able to post in: an outage found later
	// is dated from here.
	rows, err := x.pool.Query(ctx, `select p.banner_id, p.chat_id, c.updated_at from
		(select distinct banner_id, chat_id from banner_posts) p join channels c on c.chat_id = p.chat_id and c.state = 'ok'`)
	if err != nil {
		return pgstore.Wrap("report channels", err)
	}
	type alive struct {
		subject string
		at      time.Time
	}
	seen, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (alive, error) {
		var banner int
		var chat int64
		var a alive
		err := r.Scan(&banner, &chat, &a.at)
		a.subject = subject(kindPost, int64(banner), chat)
		return a, err
	})
	if err != nil {
		return pgstore.Wrap("report channels", err)
	}
	for _, a := range seen {
		if err := x.Runs.AliveAt(ctx, a.subject, a.at); err != nil {
			return err
		}
	}
	return nil
}
