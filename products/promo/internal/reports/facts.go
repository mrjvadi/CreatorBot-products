package reports

import (
	"context"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/runreport"
)

// maxPosts is how many sends a report lists, newest first.
const maxPosts = 100

// maxDays is how far back a daily chart goes.
const maxDays = 90

// facts is what the report of one run shows, read from where it is kept.
func (x *Reports) facts(ctx context.Context, r runreport.Run) (*runreport.Facts, error) {
	kind, ids := parse(r.Subject)
	f := &runreport.Facts{}
	var err error
	switch kind {
	case kindAd:
		f.Chart, err = x.days(ctx, id(ids, 0), 0)
		if err == nil {
			f.Parts, err = x.parts(ctx, subject(kindAdBot, id(ids, 0))+":")
		}
	case kindAdBot:
		f.Chart, err = x.days(ctx, id(ids, 0), id(ids, 1))
	case kindCampaign:
		err = x.posts(ctx, f, id(ids, 0), 0, 0)
		if err == nil {
			f.Parts, err = x.campaignParts(ctx, id(ids, 0))
		}
	case kindBanner:
		err = x.posts(ctx, f, 0, id(ids, 0), 0)
		if err == nil {
			f.Parts, err = x.parts(ctx, subject(kindPost, id(ids, 0))+":")
		}
	case kindPost:
		err = x.posts(ctx, f, 0, id(ids, 0), id(ids, 1))
	default:
		return nil, nil
	}
	return f, err
}

// days is the joins per day of an ad, of all bots (num 0) or one.
func (x *Reports) days(ctx context.Context, ad, num int64) ([]runreport.Day, error) {
	rows, err := x.pool.Query(ctx, `select to_char(day, 'YYYY-MM-DD'), sum(joined)::int from ad_daily_joins j where ad_id = $1::bigint
		and ($2::bigint = 0 or exists (select 1 from bot_nums n where n.bot = j.bot and n.num = $2))
		group by day order by day desc limit $3`, ad, num, maxDays)
	if err != nil {
		return nil, pgstore.Wrap("report days", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (runreport.Day, error) {
		var d runreport.Day
		return d, r.Scan(&d.Day, &d.Joined)
	})
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, pgstore.Wrap("report days", err)
}

func (x *Reports) partsWhere(ctx context.Context, where string, arg any) ([]runreport.Part, error) {
	rows, err := x.pool.Query(ctx, "select id, label, members from report_runs where "+where+" order by label, id limit 200", arg)
	if err != nil {
		return nil, pgstore.Wrap("report parts", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (runreport.Part, error) {
		var p runreport.Part
		var n int
		err := r.Scan(&p.ID, &p.Label, &n)
		if n > 0 {
			p.Joined = &n
		}
		return p, err
	})
	return out, pgstore.Wrap("report parts", err)
}

func (x *Reports) parts(ctx context.Context, prefix string) ([]runreport.Part, error) {
	return x.partsWhere(ctx, "starts_with(subject, $1)", prefix)
}

func (x *Reports) campaignParts(ctx context.Context, campaign int64) ([]runreport.Part, error) {
	return x.partsWhere(ctx, `subject in (select 'banner:' || banner_id from banner_posts where campaign_id = $1)`, campaign)
}

// shownPosts leaves out what was withdrawn before its time came: a send that
// is only planned, or cancelled by an edit or a pause before it was due.
const shownPosts = `($1::bigint = 0 or campaign_id = $1) and ($2::bigint = 0 or banner_id = $2) and ($3::bigint = 0 or chat_id = $3)
	and state <> 'planned' and (state <> 'cancelled' or bot_left or ended_at >= scheduled_at)`

// posts fills the sends of a campaign, a banner or a banner in one channel.
func (x *Reports) posts(ctx context.Context, f *runreport.Facts, campaign, banner, chat int64) error {
	if err := x.pool.QueryRow(ctx, "select count(*) from banner_posts where sent_at is not null and "+shownPosts,
		campaign, banner, chat).Scan(&f.Sends); err != nil {
		return pgstore.Wrap("report posts", err)
	}
	rows, err := x.pool.Query(ctx, `select banner_id, banner_name, chat_id, chat_title, chat_username, content, scheduled_at, end_at,
			sent_at, ended_at, deleted, main_id, messages, state, bot_left from banner_posts where `+shownPosts+`
		order by scheduled_at desc, reservation_id desc limit $4`, campaign, banner, chat, maxPosts)
	if err != nil {
		return pgstore.Wrap("report posts", err)
	}
	sends, err := pgx.CollectRows(rows, scanSend)
	if err != nil {
		return pgstore.Wrap("report posts", err)
	}
	gaps := map[string][]runreport.Gap{}
	for _, s := range sends {
		key := subject(kindPost, s.banner, s.chat)
		if _, ok := gaps[key]; !ok {
			if gaps[key], err = x.gapsOf(ctx, key); err != nil {
				return err
			}
		}
		f.Posts = append(f.Posts, s.post(x.now(), gaps[key]))
	}
	return nil
}

func (x *Reports) gapsOf(ctx context.Context, sub string) ([]runreport.Gap, error) {
	r, err := x.Runs.Latest(ctx, sub)
	if err != nil {
		return nil, nil //nolint:nilerr // no run yet: no outage was recorded
	}
	return x.Runs.Gaps(ctx, r.ID)
}

// send is one row of banner_posts.
type send struct {
	banner, chat, main          int64
	name, title, username, text string
	scheduled, end              time.Time
	sent, ended                 *time.Time
	deleted, botLeft            bool
	messages                    int
	state                       string
}

func scanSend(r pgx.CollectableRow) (send, error) {
	var s send
	err := r.Scan(&s.banner, &s.name, &s.chat, &s.title, &s.username, &s.text, &s.scheduled, &s.end, &s.sent, &s.ended,
		&s.deleted, &s.main, &s.messages, &s.state, &s.botLeft)
	return s, err
}

func (s send) status() string {
	switch {
	case s.botLeft:
		return runreport.PostBotLeft
	case s.state == "live":
		return runreport.PostLive
	case s.state == "done":
		return runreport.PostFinished
	case s.state == "cut" && s.ended != nil && s.ended.Before(s.end.Add(-time.Minute)):
		return runreport.PostManual
	case s.state == "cut":
		return runreport.PostFinished
	}
	return runreport.PostNotSent
}

// seen is how long the send was on the channel while the bot could know it:
// until it was taken down, else until now, never past the start of an outage.
func (s send) seen(now time.Time, gaps []runreport.Gap) int64 {
	until := now
	if s.deleted && s.ended != nil {
		until = *s.ended
	}
	for _, g := range gaps {
		if g.ValidUntil.After(*s.sent) && g.ValidUntil.Before(until) {
			until = g.ValidUntil
		}
	}
	return int64(max(until.Sub(*s.sent), 0) / time.Second)
}

// link is the address of the main message while it is up.
func (s send) link() string {
	const channelBase = 1_000_000_000_000
	switch {
	case s.main == 0 || s.deleted:
		return ""
	case s.username != "":
		return "https://t.me/" + s.username + "/" + strconv.FormatInt(s.main, 10)
	case s.chat < -channelBase:
		return "https://t.me/c/" + strconv.FormatInt(-s.chat-channelBase, 10) + "/" + strconv.FormatInt(s.main, 10)
	}
	return ""
}

func (s send) post(now time.Time, gaps []runreport.Gap) runreport.Post {
	p := runreport.Post{Banner: s.name, Chat: s.title, ScheduledAt: &s.scheduled, SentAt: s.sent, EndedAt: s.ended,
		Deleted: s.deleted, Messages: s.messages, Status: s.status(), Text: s.text}
	if p.Chat == "" {
		p.Chat = strconv.FormatInt(s.chat, 10)
	}
	if s.sent == nil {
		return p
	}
	p.Link = s.link()
	secs := s.seen(now, gaps)
	// A message left in the channel may be removed by hand, which Telegram
	// does not tell a bot.
	p.Seconds, p.Approx = &secs, !s.deleted
	if s.state == "live" && !s.botLeft && s.end.After(now) {
		left := int64(s.end.Sub(now) / time.Second)
		p.Remaining = &left
	}
	return p
}
