package reports

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/runreport"
)

// Feeds is the paired ممبرها as the source of stays; *members.Members
// implements it.
type Feeds interface {
	Peers(ctx context.Context) ([]string, error)
	StaysAfter(ctx context.Context, addr string, after int64) (memberlink.StaysResult, error)
	Invite(ctx context.Context, addr string, chat int64, name string) (string, error)
}

// maxPages bounds one reading of one ممبر; the rest comes next time.
const maxPages = 20

// PullStays copies onto the ad reports what each ممبر saw since the last time.
// A ممبر too old to say, or one with it switched off, is passed over.
func (x *Reports) PullStays(ctx context.Context, from Feeds) error {
	if x.On != nil && !x.On(ctx) {
		return nil
	}
	peers, err := from.Peers(ctx)
	if err != nil {
		return err
	}
	var failed []error
	for _, p := range peers {
		if err := x.pullFrom(ctx, from, p); err != nil {
			failed = append(failed, fmt.Errorf("stays of %s: %w", p, err))
		}
	}
	return errors.Join(failed...)
}

func (x *Reports) pullFrom(ctx context.Context, from Feeds, peer string) error {
	var cursor int64
	err := x.pool.QueryRow(ctx, "select cursor from member_feeds where member = $1", peer).Scan(&cursor)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return pgstore.Wrap("feed cursor", err)
	}
	for page := range maxPages {
		res, err := from.StaysAfter(ctx, peer, cursor)
		if passedOver(err) {
			return nil
		}
		if err == nil {
			err = res.Validate()
		}
		if err != nil {
			return err
		}
		// Only a ممبر that keeps stays is told whose its links are.
		if page == 0 {
			if err := x.claim(ctx, from, peer); err != nil {
				return err
			}
		}
		if err := x.apply(ctx, peer, res); err != nil {
			return err
		}
		cursor = res.Next
		if !res.More {
			break
		}
	}
	return nil
}

// passedOver reports a ممبر that has nothing to give: too old, or switched off.
func passedOver(err error) bool {
	var refused link.ErrRefused
	return errors.As(err, &refused) && (refused.Code == "unknown_op" || refused.Code == "feature_off")
}

// apply writes one page and then moves the cursor past it.
func (x *Reports) apply(ctx context.Context, peer string, res memberlink.StaysResult) error {
	for _, s := range res.Rows {
		if err := x.stay(ctx, s); err != nil {
			return err
		}
	}
	_, err := x.pool.Exec(ctx, `insert into member_feeds (member, cursor) values ($1,$2)
		on conflict (instance_id, member) do update set cursor = excluded.cursor`, peer, res.Next)
	return pgstore.Wrap("feed cursor", err)
}

// claim asks the ممبر again for the links it may have made before it kept
// stays: asking for a link's name is how it learns whose it is. A ممبر that
// answers with the stored link is the one that made it.
func (x *Reports) claim(ctx context.Context, from Feeds, peer string) error {
	rows, err := x.pool.Query(ctx, `select i.ad_id, i.bot, i.name, i.url, a.chat_id from ad_invites i
		join ads a on a.id = i.ad_id where not i.claimed and a.chat_id < 0 and a.archived_at is null
		order by i.ad_id, i.bot limit 100`)
	if err != nil {
		return pgstore.Wrap("unclaimed links", err)
	}
	type invite struct {
		ad             int32
		bot, name, url string
		chat           int64
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (invite, error) {
		var i invite
		return i, r.Scan(&i.ad, &i.bot, &i.name, &i.url, &i.chat)
	})
	if err != nil {
		return pgstore.Wrap("unclaimed links", err)
	}
	for _, i := range list {
		url, err := from.Invite(ctx, peer, i.chat, i.name)
		if err != nil || url != i.url {
			continue // another ممبر's channel, or not reachable now
		}
		if _, err := x.pool.Exec(ctx, "update ad_invites set claimed = true where ad_id = $1 and bot = $2", i.ad, i.bot); err != nil {
			return pgstore.Wrap("claimed link", err)
		}
	}
	return nil
}

// linkName is an ad's link for one bot (ads.InviteName).
var linkName = regexp.MustCompile(`^p([0-9]+)b([0-9]+)$`)

func parseLink(name string) (ad, num int64, ok bool) {
	m := linkName.FindStringSubmatch(name)
	if m == nil {
		return 0, 0, false
	}
	ad, errAd := strconv.ParseInt(m[1], 10, 64)
	num, errNum := strconv.ParseInt(m[2], 10, 64)
	return ad, num, errAd == nil && errNum == nil
}

// stay writes one stay on the ad's report and the bot's own.
func (x *Reports) stay(ctx context.Context, s memberlink.Stay) error {
	ad, num, ok := parseLink(s.Name)
	if !ok {
		return nil // not an ad's link
	}
	rec := runreport.StayRecord{User: s.User, Joined: time.UnixMilli(s.Joined), LeftApprox: s.Approx, InGap: s.InGap, Source: s.Source}
	if s.Left > 0 {
		left := time.UnixMilli(s.Left)
		rec.Left = &left
	}
	for _, sub := range []string{subject(kindAd, ad), subject(kindAdBot, ad, num)} {
		if err := x.Runs.PutStay(ctx, sub, rec); err != nil {
			return err
		}
	}
	return nil
}
