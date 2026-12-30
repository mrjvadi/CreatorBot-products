package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// «مجموعه‌ها»: a folder sold as a multi-episode set. The user opens a series,
// sees what they own and what is new, and buys the whole set (future episodes
// included) or one episode.
//
//	sr:l                 the list
//	sr:o:<id>            a series page
//	sr:s:<id>:<n|o>:<t>:<p>  its «جدید» (n) or «خریداری‌شده» (o) section, page p; t is
//	                     the unix time of the visit before this one (0: the first), carried
//	                     in the button so «new» means the same on every page
//	sr:e:<id>:<code id>  an episode was tapped: deliver it, or offer it for sale
//
// Buying goes through the shared flow (user_buy.go).

const seriesPageSize = 8

type seriesStore interface {
	Series(ctx context.Context, id int64) (store.Series, error)
	SeriesList(ctx context.Context, onlyVisible bool) ([]store.Series, error)
	SeriesEpisodes(ctx context.Context, seriesID int64) ([]store.Episode, error)
	UserSeriesGrant(ctx context.Context, user, seriesID int64) (store.SeriesGrant, error)
	SeriesAccessFor(ctx context.Context, user int64, codeID string) (store.SeriesAccess, error)
	TouchSeriesSeen(ctx context.Context, user, seriesID int64, now time.Time) (time.Time, error)
	SweepSeries(ctx context.Context) (int, error)
	ClaimSeriesNotices(ctx context.Context, limit int, now time.Time) ([]store.SeriesNotice, error)
	SkipSeriesNotice(ctx context.Context, n store.SeriesNotice) error
}

func init() {
	RegisterCallback("sr:", Callback{Run: seriesCallback})
	RegisterCommand("series", Command{Public: true, Run: func(ctx context.Context, b *Bot, c CmdContext) string {
		b.showSeriesList(ctx, c.Chat, 0)
		return ""
	}})
	RegisterEvidenceProvider(EvidenceProvider{Name: "series", Order: 25, Run: seriesEvidence})
}

// seriesEvidence marks an episode of a paid series the user does not hold. A
// store that cannot be read is "unverifiable": the delivery says try again
// rather than giving away a paid episode.
func seriesEvidence(ctx context.Context, b *Bot, c code.Code, user int64, ev *gate.Evidence) bool {
	ss, ok := storeAs[seriesStore](b)
	if !ok {
		return false
	}
	a, err := ss.SeriesAccessFor(ctx, user, string(c.ID))
	if err != nil {
		b.log.Warn("series access", "slug", c.Slug, "err", err)
		ev.SeriesLocked = true
		return true
	}
	ev.SeriesLocked = a.SeriesID != 0 && a.Paid && !a.Owned
	return false
}

// splitEpisodes divides a series' episodes for one user: what they own and
// already saw, and what is «جدید»: not owned, or added since they last opened
// the series. A first visit (seen is zero) shows an owned episode as owned.
func splitEpisodes(eps []store.Episode, g store.SeriesGrant, seen time.Time) (owned, fresh []store.Episode) {
	for _, e := range eps {
		switch {
		case !g.Owns(e.CodeID):
			fresh = append(fresh, e)
		case !seen.IsZero() && e.AddedAt.After(seen):
			fresh = append(fresh, e)
		default:
			owned = append(owned, e)
		}
	}
	return owned, fresh
}

func seriesCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	verb, rest, _ := strings.Cut(c.Arg, ":")
	switch verb {
	case "l":
		b.showSeriesList(ctx, c.Chat, c.MessageID)
	case "o":
		if id, err := strconv.ParseInt(rest, 10, 64); err == nil {
			b.showSeries(ctx, c.Chat, c.MessageID, c.User, id)
		}
	case "s":
		f := strings.Split(rest, ":")
		if len(f) == 4 {
			id, _ := strconv.ParseInt(f[0], 10, 64)
			prev, _ := strconv.ParseInt(f[2], 10, 64)
			page, _ := strconv.Atoi(f[3])
			b.showSeriesSection(ctx, c.Chat, c.MessageID, c.User, id, f[1] == "n", timeFromUnix(prev), page)
		}
	case "e":
		idStr, codeID, _ := strings.Cut(rest, ":")
		if id, err := strconv.ParseInt(idStr, 10, 64); err == nil && codeID != "" {
			return b.openEpisode(ctx, c, id, codeID)
		}
	}
	return CallbackAnswer{}
}

func (b *Bot) showSeriesList(ctx context.Context, chat, edit int64) {
	var list []store.Series
	if ss, ok := storeAs[seriesStore](b); ok {
		list, _ = ss.SeriesList(ctx, true)
	}
	if len(list) == 0 {
		b.say(ctx, chat, edit, "series.none", nil, rowsKB(b.userHomeRow(ctx)), "")
		return
	}
	var s ui.Screen
	for _, v := range list {
		s.Add(ui.Cb("🎬 "+shorten(v.Title, 40), "sr:o:"+strconv.FormatInt(v.ID, 10)))
	}
	s.Add(b.userHomeRow(ctx)...)
	b.say(ctx, chat, edit, "series.list", nil, s.Markup(), "")
}

// openEpisode answers a tap on an episode: owned (or free) goes through the
// normal redeem, so every other gate still applies; an unowned one opens the
// way to buy it.
func (b *Bot) openEpisode(ctx context.Context, c CallbackCtx, seriesID int64, codeID string) CallbackAnswer {
	cd, err := b.store.Code(ctx, code.ID(codeID))
	if err != nil {
		return b.toast(ctx, "toast.episode_gone")
	}
	ss, ok := storeAs[seriesStore](b)
	if !ok {
		return CallbackAnswer{}
	}
	a, err := ss.SeriesAccessFor(ctx, c.User, codeID)
	if err != nil {
		return b.toast(ctx, "toast.try_later")
	}
	if a.SeriesID == 0 || !a.Paid || a.Owned {
		b.redeem(ctx, c.Chat, c.User, string(cd.Slug), 0)
		return CallbackAnswer{}
	}
	b.seriesOffer(ctx, c.Chat, c.MessageID, c.User, a.SeriesID, codeID)
	return CallbackAnswer{}
}

// seriesOffer shows how to buy an episode: the episode itself when the series
// sells episodes, else the whole series.
func (b *Bot) seriesOffer(ctx context.Context, chat, edit, user, seriesID int64, codeID string) {
	svc, ss := paySvc(), seriesStore(nil)
	if s, ok := storeAs[seriesStore](b); ok {
		ss = s
	}
	if svc == nil || ss == nil {
		b.sayKey(ctx, chat, edit, "pay.none", nil)
		return
	}
	v, err := ss.Series(ctx, seriesID)
	if err != nil {
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return
	}
	t := buyTarget{kind: pay.KindSeries, series: seriesID}
	if v.PriceEpisode > 0 && codeID != "" {
		t = buyTarget{kind: pay.KindEpisode, series: seriesID, code: codeID}
	}
	subj, err := svc.SeriesSubject(ctx, seriesID, t.code)
	if err != nil {
		b.sayKey(ctx, chat, edit, "series.not_for_sale", nil)
		return
	}
	// Both prices on offer: the other one is a button away.
	var whole []ui.Btn
	if t.kind == pay.KindEpisode && v.PriceSeries > 0 {
		label := b.label(ctx, "btn.buy_series") + " (" + payment.Money(v.PriceSeries, v.Currency) + ")"
		whole = []ui.Btn{ui.Cb(label, "by:"+buyTarget{kind: pay.KindSeries, series: seriesID}.token())}
	}
	b.showBuyOptions(ctx, svc, chat, edit, user, t, subj, "", whole)
}

// seriesPaywall is the gate saying «episode of a paid series»: the same offer
// as tapping the locked episode, with the code remembered so a purchase hands
// it over.
func (b *Bot) seriesPaywall(ctx context.Context, chat, edit, user int64, c code.Code) bool {
	ss, ok := storeAs[seriesStore](b)
	if !ok || paySvc() == nil {
		return false
	}
	a, err := ss.SeriesAccessFor(ctx, user, string(c.ID))
	if err != nil || a.SeriesID == 0 {
		return false
	}
	b.setPending(ctx, user, pendingState{kind: pendingPaywall, slug: entryOf(ctx, c)})
	b.seriesOffer(ctx, chat, edit, user, a.SeriesID, string(c.ID))
	return true
}

// unixOrZero is a time as unix seconds, 0 for the zero time.
func unixOrZero(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

func timeFromUnix(n int64) time.Time {
	if n <= 0 {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// sweepSeries announces new episodes: it queues one notice per whole-series
// buyer for every episode the series did not know, then sends a batch. A
// notice is claimed once (a restart never repeats it), and a user who blocked
// the bot is marked and skipped. Sending is paced well under Telegram's limit.
func (b *Bot) sweepSeries(ctx context.Context) {
	ss, ok := storeAs[seriesStore](b)
	if !ok {
		return
	}
	b.seriesTick++
	if b.seriesTick%6 == 1 { // looking for new episodes: once a minute is plenty
		if _, err := ss.SweepSeries(ctx); err != nil {
			b.log.Warn("series sweep", "err", err)
			return
		}
	}
	batch, err := ss.ClaimSeriesNotices(ctx, seriesNoticeBatch, b.now())
	if err != nil {
		b.log.Warn("series notices", "err", err)
		return
	}
	for _, n := range batch {
		if ctx.Err() != nil {
			return
		}
		b.sendSeriesNotice(ctx, ss, n)
		b.sleep(ctx, seriesNoticeGap)
	}
}

const (
	seriesNoticeBatch = 100
	seriesNoticeGap   = 35 * time.Millisecond
)

func (b *Bot) sendSeriesNotice(ctx context.Context, ss seriesStore, n store.SeriesNotice) {
	button := ui.Primary(b.label(ctx, "btn.get_episode"), "sr:e:"+strconv.FormatInt(n.SeriesID, 10)+":"+n.CodeID)
	vals := bottext.Values{"title": n.SeriesTitle, "episode": n.Title}
	err := b.words.Say(ctx, n.User, "series.new_episode", vals, func(html string) error {
		kb := botcopy.Arranged(ctx, b.words, "series.new_episode", rowsKB([]ui.Btn{button}))
		_, err := b.tg.SendMessage(ctx, n.User, html, kb)
		return err
	})
	if err == nil {
		return
	}
	var api *tg.APIError
	if errors.As(err, &api) && api.IsBlocked() {
		_ = ss.SkipSeriesNotice(ctx, n)
		_ = b.store.MarkBlocked(ctx, n.User)
		return
	}
	if errors.As(err, &api) && api.IsTooManyRequests() {
		b.limited(ctx, api.RetryAfter)
	}
	b.log.Info("series notice not delivered", "user", n.User, "err", err)
}
