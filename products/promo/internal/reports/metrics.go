package reports

import (
	"context"

	"github.com/mrjvadi/products/kit/runreport"
)

// Metrics is what a run of this bot cannot measure. Telegram gives no view
// count of a channel post. Who saw a join button is told by the bots that show
// it, and who came and went by the ممبر that made its link: what one of them
// cannot say yet is named as needing an update, never shown as 0.
func (x *Reports) Metrics(r runreport.Run) runreport.Metrics {
	kind, ids := parse(r.Subject)
	switch kind {
	case kindAd, kindAdBot:
		return x.adMetrics(context.Background(), r, id(ids, 0), id(ids, 1))
	}
	// Banners have link buttons only: nobody joins through a link of theirs.
	return runreport.Metrics{NoViews: true, NoMembers: true, NoLeaves: true}
}

func (x *Reports) adMetrics(ctx context.Context, r runreport.Run, ad, num int64) runreport.Metrics {
	m := runreport.Metrics{NoShows: true}
	// Joins are counted only through a ممبر's named link.
	var counted, stays bool
	err := x.pool.QueryRow(ctx, `select count(*) > 0, coalesce(bool_or(i.claimed), false) from ad_invites i where i.ad_id = $1::bigint
		and ($2::bigint = 0 or exists(select 1 from bot_nums n where n.bot = i.bot and n.num = $2))`, ad, num).Scan(&counted, &stays)
	m.NoMembers = err != nil || !counted
	if err != nil || !stays {
		m.NoLeaves, m.NoUsers = true, true
		if !m.NoMembers {
			m.NeedsUpdate = append(m.NeedsUpdate, runreport.ShowLeft, runreport.ShowUsers)
		}
	}
	reporting, silent, err := x.reporting(ctx, ad, num)
	switch {
	case err != nil:
		x.log.Warn("reports: who reports sightings", "err", err)
		m.NoViews = true
	case reporting == 0 && r.Viewers == 0:
		m.NoViews = true
		m.NeedsUpdate = append(m.NeedsUpdate, runreport.ShowViewers)
	case silent > 0:
		m.Partial = append(m.Partial, runreport.ShowViewers)
	}
	return m
}

// reporting counts, of the bots showing the ad (or the one numbered num), those
// that lately said they report sightings and those that did not.
func (x *Reports) reporting(ctx context.Context, ad, num int64) (yes, no int, err error) {
	var bots []string
	switch {
	case num > 0:
		var bot string
		if err := x.pool.QueryRow(ctx, "select bot from bot_nums where num = $1::bigint", num).Scan(&bot); err != nil {
			return 0, 0, err
		}
		bots = []string{bot}
	case x.Targets != nil:
		if bots, err = x.Targets(ctx, ad); err != nil {
			return 0, 0, err
		}
	}
	err = x.pool.QueryRow(ctx, "select count(*) from bot_sightings where bot = any($1) and seen_at > $2",
		bots, x.now().Add(-reportsFor)).Scan(&yes)
	return yes, len(bots) - yes, err
}
