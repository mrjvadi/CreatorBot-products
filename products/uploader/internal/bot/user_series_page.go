package bot

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/payment"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The page of one series and its two sections of episodes.

func (b *Bot) showSeries(ctx context.Context, chat, edit, user, id int64) {
	ss, ok := storeAs[seriesStore](b)
	if !ok {
		return
	}
	v, err := ss.Series(ctx, id)
	if err != nil || !v.Visible {
		b.sayKey(ctx, chat, edit, "series.gone", nil)
		return
	}
	eps, err := ss.SeriesEpisodes(ctx, id)
	g, err2 := ss.UserSeriesGrant(ctx, user, id)
	if err != nil || err2 != nil {
		b.log.Warn("series page", "series", id, "err", err, "err2", err2)
		b.sayKey(ctx, chat, edit, texts.KeyTryLater, nil)
		return
	}
	seen, _ := ss.TouchSeriesSeen(ctx, user, id, b.now())
	kb := b.seriesKeyboard(ctx, v, g, eps, seen)
	tail := b.seriesDetails(ctx, chat, v, g, len(eps))
	vals := bottext.Values{"title": v.Title}
	if b.sendSeriesCover(ctx, chat, v, vals, kb, tail) {
		return
	}
	b.say(ctx, chat, edit, "series.page", vals, kb, tail)
}

func (b *Bot) seriesKeyboard(ctx context.Context, v store.Series, g store.SeriesGrant, eps []store.Episode, seen time.Time) *tg.InlineKeyboardMarkup {
	owned, fresh := splitEpisodes(eps, g, seen)
	sid := strconv.FormatInt(v.ID, 10)
	prevKey := ":" + strconv.FormatInt(unixOrZero(seen), 10) + ":0"
	var s ui.Screen
	if !g.Whole && v.PriceSeries > 0 {
		s.Add(ui.Success(b.label(ctx, "btn.buy_series"), "by:"+buyTarget{kind: pay.KindSeries, series: v.ID}.token()))
	}
	if len(fresh) > 0 {
		s.Add(ui.Primary(b.label(ctx, "btn.series_new")+" ("+ui.Int(int64(len(fresh)))+")", "sr:s:"+sid+":n"+prevKey))
	}
	if len(owned) > 0 {
		s.Add(ui.Cb(b.label(ctx, "btn.series_owned")+" ("+ui.Int(int64(len(owned)))+")", "sr:s:"+sid+":o"+prevKey))
	}
	s.Add(b.backRow(ctx, "sr:l")...)
	s.Add(b.userHomeRow(ctx)...)
	return s.Markup()
}

// seriesDetails is what the bot writes under the owner's title line: the
// description, the number of episodes, the prices and what the person holds.
func (b *Bot) seriesDetails(ctx context.Context, chat int64, v store.Series, g store.SeriesGrant, episodes int) string {
	var lines []string
	line := func(key string, vals bottext.Values) { lines = append(lines, b.words.HTML(ctx, chat, key, vals)) }
	if d := strings.TrimSpace(v.Description); d != "" {
		lines = append(lines, ui.Esc(d), "")
	}
	line("series.count", bottext.Values{"count": ui.Int(int64(episodes))})
	if v.Free() {
		line("series.price_free", nil)
	} else {
		if v.PriceSeries > 0 {
			line("series.price_whole", bottext.Values{"amount": payment.Money(v.PriceSeries, v.Currency)})
		}
		if v.PriceEpisode > 0 {
			line("series.price_episode", bottext.Values{"amount": payment.Money(v.PriceEpisode, v.Currency)})
		}
	}
	if g.Whole {
		line("series.owned", nil)
	}
	if episodes == 0 {
		line("series.no_episodes", nil)
	}
	return strings.Join(lines, "\n")
}

// sendSeriesCover sends the page as a photo with its cover, false when there is
// none or it cannot be sent. A photo has no text to edit, so each next screen
// arrives as a new message.
func (b *Bot) sendSeriesCover(ctx context.Context, chat int64, v store.Series, vals bottext.Values, kb *tg.InlineKeyboardMarkup, tail string) bool {
	if !v.Cover.IsSet() || v.Cover.TokenFingerprint != b.fingerprint {
		return false
	}
	sender, can := b.optSender()
	if !can {
		return false
	}
	kb = botcopy.Arranged(ctx, b.words, "series.page", kb)
	err := b.words.Say(ctx, chat, "series.page", vals, func(html string) error {
		caption := shorten(html+"\n\n"+tail, 1000)
		_, err := sender.SendFileOpts(ctx, chat, "photo", v.Cover.FileID, caption, tg.SendOpts{ParseMode: "HTML", ReplyMarkup: kb})
		return err
	})
	if err != nil {
		b.log.Warn("series cover", "series", v.ID, "err", err)
	}
	return err == nil
}

func (b *Bot) showSeriesSection(ctx context.Context, chat, edit, user, id int64, fresh bool, seen time.Time, page int) {
	ss, ok := storeAs[seriesStore](b)
	if !ok {
		return
	}
	v, err := ss.Series(ctx, id)
	if err != nil {
		return
	}
	eps, _ := ss.SeriesEpisodes(ctx, id)
	g, _ := ss.UserSeriesGrant(ctx, user, id)
	owned, news := splitEpisodes(eps, g, seen)
	list, key, letter := owned, "series.section_owned", "o"
	if fresh {
		list, key, letter = news, "series.section_new", "n"
	}
	total := ui.Pages(len(list), seriesPageSize)
	page = ui.Clamp(page, total)
	from := page * seriesPageSize
	to := min(from+seriesPageSize, len(list))
	var s ui.Screen
	sid := strconv.FormatInt(id, 10)
	for _, e := range list[from:to] {
		mark := "▶️ "
		if !g.Owns(e.CodeID) {
			mark = "🔒 "
		}
		s.Add(ui.Cb(mark+shorten(e.Title, 40), "sr:e:"+sid+":"+e.CodeID))
	}
	tail := ""
	if len(list) == 0 {
		tail = b.words.HTML(ctx, chat, "series.section_empty", nil)
	}
	if total > 1 {
		s.Add(ui.Pager(page, total, "sr:s:"+sid+":"+letter+":"+strconv.FormatInt(unixOrZero(seen), 10)+":")...)
	}
	s.Add(b.backRow(ctx, "sr:o:"+sid)...)
	b.say(ctx, chat, edit, key, bottext.Values{"title": v.Title, "page": ui.PageOf(page, total)}, s.Markup(), tail)
}
