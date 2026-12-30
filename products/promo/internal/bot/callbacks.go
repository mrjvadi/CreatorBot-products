package bot

import (
	"context"
	"errors"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// Callback data. Numbers are ad ids, page numbers, tag ids or chat ids.
const (
	cbHome   = "h"
	cbLang   = "lg" // and "lg:" + code
	cbStats  = "s"
	cbNew    = "n"
	cbList   = "l:"  // + page, 0-based
	cbAd     = "a:"  // + ad id
	cbPause  = "p:"  // + ad id
	cbResume = "r:"  // + ad id
	cbEndAsk = "e:"  // + ad id
	cbEndYes = "E:"  // + ad id
	wzChan   = "wc:" // + chat id
	wzMode   = "wm:" // + 1 (mandatory) or 0
	wzAll    = "wa"
	wzTags   = "wg"
	wzTag    = "wt:" // + tag id
	wzTagsOK = "wd"
	wzWhen   = "ww:" // + preset key
	wzCreate = "wy"
)

// handleCallback answers a button press. Pressing is allowed only to admins of
// this bot, and each button to the admins who hold its permission.
func (b *Bot) handleCallback(ctx context.Context, q *tg.CallbackQuery) {
	if q.Message == nil {
		b.answer(ctx, q.ID, "")
		return
	}
	chat, msg := q.Message.Chat.ID, q.Message.MessageID
	if b.cfg.Words.Said(ctx, b.tg, b.log, q) {
		return
	}
	a, err := b.st.Admin(ctx, q.From.ID)
	if err != nil {
		b.deny(ctx, q, err)
		return
	}
	toast, s := b.route(ctx, a, q.Data)
	b.answer(ctx, q.ID, toast)
	if s != nil {
		b.show(ctx, chat, msg, *s)
	}
}

// deny answers a press by someone who is not an admin, or whose rights could
// not be read.
func (b *Bot) deny(ctx context.Context, q *tg.CallbackQuery, err error) {
	if !errors.Is(err, store.ErrNotFound) {
		b.log.Warn("reading admin", "err", err)
		b.noteErr(err)
		b.answer(ctx, q.ID, b.words(ctx).T(texts.Busy))
		return
	}
	b.sayStranger(ctx, &q.From, func(html string) error {
		b.answer(ctx, q.ID, plain(html))
		return nil
	})
}

// sayStranger hands send the one line for a person who does not run the bot.
func (b *Bot) sayStranger(ctx context.Context, from *tg.User, send func(html string) error) {
	ctx = kitcopy.WithPerson(ctx, from.FirstName, from.Username)
	if err := b.cfg.Words.Say(ctx, from.ID, b.strangerKey(ctx), nil, send); err != nil {
		b.log.Info("answering a stranger", "err", err)
	}
}

// strangerKey is what a person who does not run the bot is told now.
func (b *Bot) strangerKey(ctx context.Context) string {
	if !b.on(ctx, texts.FeatureBot) {
		return botcopy.KeyPaused
	}
	return botcopy.KeyStranger
}

// plain is a rendered text without its styles, for a toast. Every leaf of the
// HTML is escaped, so each "<" left in it opens a tag.
func plain(rendered string) string { return html.UnescapeString(tags.ReplaceAllString(rendered, "")) }

var tags = regexp.MustCompile(`<[^>]*>`)

func (b *Bot) answer(ctx context.Context, id, text string) {
	if err := b.tg.AnswerCallbackQuery(ctx, id, text, false); err != nil {
		b.log.Debug("answerCallbackQuery", "err", err)
	}
}

// featureOfButton is the switch a button needs, "" when it needs none here.
// Resuming starts something; pausing and ending are never refused.
func featureOfButton(data string) string {
	switch {
	case data == cbStats:
		return texts.FeatureStats
	case strings.HasPrefix(data, "B"):
		return texts.FeatureBanners
	case strings.HasPrefix(data, "w") || data == cbNew || strings.HasPrefix(data, cbResume):
		return texts.FeatureJoinButtons
	}
	return ""
}

// route turns a button into a toast and the screen to show (nil: leave the
// message as it is).
func (b *Bot) route(ctx context.Context, a admin.Admin, data string) (string, *screen) {
	show := func(s screen) (string, *screen) { return "", &s }
	if key := featureOfButton(data); key != "" && !b.on(ctx, key) {
		return b.words(ctx).T(texts.FeatureOff), nil
	}
	switch {
	case data == cbLang || strings.HasPrefix(data, cbLang+":"):
		return b.routeLanguage(ctx, a, data)
	case data == cbHome:
		b.drafts.drop(ctx, a.TelegramID)
		return show(b.homeScreen(ctx))
	case data == cbStats:
		return b.routeStats(ctx, a)
	case data == cbReports || strings.HasPrefix(data, cbReport):
		return b.routeReports(ctx, a, data)
	case strings.HasPrefix(data, "B"):
		return b.routeBanners(ctx, a, data)
	case strings.HasPrefix(data, "w") || data == cbNew:
		return b.routeWizard(ctx, a, data)
	}
	if !a.Can(admin.Ads) {
		return b.words(ctx).T(texts.NoPermission), nil
	}
	return b.routeAd(ctx, data)
}

func (b *Bot) routeStats(ctx context.Context, a admin.Admin) (string, *screen) {
	if !a.Can(admin.Stats) {
		return b.words(ctx).T(texts.NoPermission), nil
	}
	s := b.statsScreen(ctx)
	return "", &s
}

// routeLanguage opens the language picker or stores a pick from it.
func (b *Bot) routeLanguage(ctx context.Context, a admin.Admin, data string) (string, *screen) {
	if !b.offers(ctx) {
		return b.words(ctx).T(texts.FeatureOff), nil
	}
	if code, picked := strings.CutPrefix(data, cbLang+":"); picked {
		return b.choose(ctx, a.TelegramID, code)
	}
	s := b.languageScreen(ctx)
	return "", &s
}

// routeAd handles the buttons of the list and of one ad.
func (b *Bot) routeAd(ctx context.Context, data string) (string, *screen) {
	prefix := data
	if i := strings.Index(data, ":"); i >= 0 {
		prefix = data[:i+1]
	}
	n, err := strconv.Atoi(strings.TrimPrefix(data, prefix))
	if err != nil || n < 0 || n > math.MaxInt32 {
		return "", nil
	}
	id := int32(n) //nolint:gosec // n is checked to be within 0..MaxInt32 just above
	switch prefix {
	case cbList:
		s := b.listScreen(ctx, n)
		return "", &s
	case cbAd:
		s := b.adScreen(ctx, id)
		return "", &s
	case cbEndAsk:
		s := b.endScreen(ctx, id)
		return "", &s
	case cbPause:
		return b.change(ctx, id, ads.Pause)
	case cbResume:
		return b.change(ctx, id, ads.Resume)
	case cbEndYes:
		return b.change(ctx, id, ads.End)
	}
	return "", nil
}

// change applies an action on the ad as it is right now; a second admin's
// edit between the screen and the tap shows up as the stale toast.
func (b *Bot) change(ctx context.Context, id int32, act ads.Action) (string, *screen) {
	cur, err := b.st.Ad(ctx, id)
	if err == nil {
		_, err = b.st.ChangeState(ctx, id, cur.Version, act, b.now().UnixMilli())
	}
	switch {
	case err == nil:
	case errors.Is(err, store.ErrStale):
		return b.words(ctx).T(texts.Stale), nil
	case errors.Is(err, ads.ErrBadTransition), errors.Is(err, ads.ErrExpired):
		return b.words(ctx).T(texts.Stale), nil
	default:
		b.log.Warn("changing an ad", "ad", id, "err", err)
		return b.words(ctx).T(texts.Busy), nil
	}
	s := b.adScreen(ctx, id)
	return b.words(ctx).T(texts.UpdatedButton), &s
}
