package reports

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/pgstore"
)

// Lost notes that the bot can no longer post in chat. at is when Telegram
// said so, zero when a check found out. It returns until when the figures are
// good; opened is false when this outage was noted already.
func (x *Reports) Lost(ctx context.Context, chat int64, at time.Time, by int64) (until time.Time, opened bool, err error) {
	if err := x.Sync(ctx); err != nil {
		x.log.Warn("reports: before an outage", "err", err)
	}
	subjects, err := x.postSubjects(ctx, chat)
	if err != nil {
		return time.Time{}, false, err
	}
	for _, s := range subjects {
		o, first, err := x.Runs.Lose(ctx, s, at, by)
		if err != nil {
			return time.Time{}, false, err
		}
		if first && (until.IsZero() || o.ValidUntil.Before(until)) {
			until, opened = o.ValidUntil, true
		}
	}
	return until, opened, nil
}

// Back notes that the bot can post in chat again and closes the outage: no
// people are recorded for a banner, so nobody has to be asked again. Whether
// an older post is still up is not something a bot can ask.
func (x *Reports) Back(ctx context.Context, chat int64) error {
	subjects, err := x.postSubjects(ctx, chat)
	if err != nil {
		return err
	}
	for _, s := range subjects {
		if err := x.Runs.Return(ctx, s); err != nil {
			return err
		}
	}
	return x.Runs.Recheck(ctx, noPeople, 1)
}

func noPeople(context.Context, string, int64) (in, known bool) { return false, false }

func (x *Reports) postSubjects(ctx context.Context, chat int64) ([]string, error) {
	rows, err := x.pool.Query(ctx, `select distinct banner_id from banner_posts where chat_id = $1`, chat)
	if err != nil {
		return nil, pgstore.Wrap("report channel", err)
	}
	banners, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return nil, pgstore.Wrap("report channel", err)
	}
	out := make([]string, len(banners))
	for i, b := range banners {
		out[i] = subject(kindPost, b, chat)
	}
	return out, nil
}

// Cover is what the paired ممبرها say about one chat now.
type Cover struct {
	Chat int64
	OK   bool
}

// AdLost is an ad whose joins stopped being counted.
type AdLost struct {
	Title string
	Until time.Time
}

// Watch compares the running ads with what the ممبرها say: a channel none of
// them administers any more is an outage of its ads, dated from the last time
// it was seen covered. A channel that is not listed says nothing (a ممبر that
// cannot be asked is not a bot that left).
func (x *Reports) Watch(ctx context.Context, covers []Cover) ([]AdLost, error) {
	ok := map[int64]bool{}
	for _, c := range covers {
		ok[c.Chat] = ok[c.Chat] || c.OK
	}
	rows, err := x.pool.Query(ctx, `select a.chat_id, a.title, r.subject from ads a join report_runs r
		on r.subject = 'ad:' || a.id or starts_with(r.subject, 'adbot:' || a.id || ':')
		where a.state in ('active', 'paused') and a.chat_id < 0 and r.ended_at is null order by r.subject`)
	if err != nil {
		return nil, pgstore.Wrap("report covers", err)
	}
	type watched struct {
		chat           int64
		title, subject string
	}
	runs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (watched, error) {
		var w watched
		return w, r.Scan(&w.chat, &w.title, &w.subject)
	})
	if err != nil {
		return nil, pgstore.Wrap("report covers", err)
	}
	var lost []AdLost
	for _, w := range runs {
		covered, listed := ok[w.chat]
		if !listed {
			continue
		}
		if !covered {
			o, first, err := x.Runs.Lose(ctx, w.subject, time.Time{}, 0)
			if err != nil {
				return lost, err
			}
			if kind, _ := parse(w.subject); first && kind == kindAd {
				lost = append(lost, AdLost{Title: w.title, Until: o.ValidUntil})
			}
			continue
		}
		if err := x.Runs.Return(ctx, w.subject); err != nil {
			return lost, err
		}
		if err := x.Runs.Alive(ctx, w.subject); err != nil {
			return lost, err
		}
	}
	return lost, x.Runs.Recheck(ctx, noPeople, 1)
}
