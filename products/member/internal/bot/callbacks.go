package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/texts"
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
	if !b.cfg.Features.On(ctx, settings.FeatureStrangerReply) {
		b.answer(ctx, q.ID, "")
		return
	}
	b.sayStranger(ctx, &q.From, func(html string) error {
		b.answer(ctx, q.ID, kitcopy.Toast(html))
		return nil
	})
}

// sayStranger hands send the one line for a person who does not run the bot.
func (b *Bot) sayStranger(ctx context.Context, from *tg.User, send func(html string) error) {
	ctx = kitcopy.WithPerson(ctx, from.FirstName, from.Username)
	if err := b.cfg.Words.Say(ctx, from.ID, botcopy.KeyStranger, nil, send); err != nil {
		b.log.Info("answering a stranger", "err", err)
	}
}

func (b *Bot) answer(ctx context.Context, id, text string) {
	if err := b.tg.AnswerCallbackQuery(ctx, id, text, false); err != nil {
		b.log.Debug("answerCallbackQuery", "err", err)
	}
}

// route turns a button into a toast and the screen to show (nil: leave the
// message as it is).
func (b *Bot) route(ctx context.Context, a admin.Admin, data string) (string, *screen) {
	deny := func() (string, *screen) { return b.words(ctx).T(texts.NoPermission), nil }
	show := func(s screen) (string, *screen) { return "", &s }
	switch {
	case data == cbLang || strings.HasPrefix(data, cbLang+":"):
		if !b.offers(ctx) { // an old button
			return b.off(ctx, a)
		}
		if code, chosen := strings.CutPrefix(data, cbLang+":"); chosen {
			return b.choose(ctx, a.TelegramID, code)
		}
		return show(b.languageScreen(ctx))
	case data == cbHome:
		return show(b.homeScreen(ctx))
	case data == cbStats:
		if !a.Can(admin.Stats) {
			return deny()
		}
		if !b.cfg.Features.On(ctx, settings.FeatureStats) { // an old button
			return b.off(ctx, a)
		}
		return show(b.statsScreen(ctx))
	case data == cbBots:
		if !a.Can(admin.Bots) {
			return deny()
		}
		return show(b.botsScreen(ctx))
	case strings.HasPrefix(data, cbChannels):
		page, _ := strconv.Atoi(strings.TrimPrefix(data, cbChannels))
		return show(b.channelsScreen(ctx, page))
	}
	return b.routeChannel(ctx, a, data)
}

// off answers a button of a switched-off feature: the owner's sentence, and the
// home screen, which no longer shows the button.
func (b *Bot) off(ctx context.Context, a admin.Admin) (string, *screen) {
	home := b.homeScreen(ctx)
	return kitcopy.Toast(b.offText(ctx, a.TelegramID)), &home
}

// offText is the owner's sentence for a switched-off part.
func (b *Bot) offText(ctx context.Context, user int64) string {
	said := b.words(ctx).T(texts.Busy)
	if err := b.cfg.Words.Say(ctx, user, botcopy.KeyFeatureOff, nil, func(html string) error {
		said = html
		return nil
	}); err != nil {
		b.log.Info("saying a feature is off", "err", err)
	}
	return said
}

// routeChannel handles the buttons that name one channel.
func (b *Bot) routeChannel(ctx context.Context, a admin.Admin, data string) (string, *screen) {
	prefix, rest, ok := strings.Cut(data, ":")
	chatID, err := strconv.ParseInt(rest, 10, 64)
	if !ok || err != nil || chatID >= 0 {
		return "", nil
	}
	edit := a.Can(admin.Channels)
	switch prefix + ":" {
	case cbChannel:
		s := b.channelScreen(ctx, chatID, edit)
		return "", &s
	case cbToggle:
		return b.toggle(ctx, a, chatID, edit)
	case cbRecheck:
		return b.recheck(ctx, chatID, edit)
	}
	return "", nil
}

func (b *Bot) toggle(ctx context.Context, a admin.Admin, chatID int64, edit bool) (string, *screen) {
	if !edit {
		return b.words(ctx).T(texts.NoPermission), nil
	}
	if !b.cfg.Features.On(ctx, settings.FeatureAcceptRequests) { // an old button
		s := b.channelScreen(ctx, chatID, edit)
		return kitcopy.Toast(b.offText(ctx, a.TelegramID)), &s
	}
	c, err := b.st.Channel(ctx, chatID)
	if err == nil {
		_, err = b.st.SetAcceptRequests(ctx, chatID, !c.AcceptRequests)
	}
	if err != nil {
		b.log.Warn("changing the request rule", "chat", chatID, "err", err)
		return b.words(ctx).T(texts.Busy), nil
	}
	s := b.channelScreen(ctx, chatID, edit)
	return b.words(ctx).T(texts.Updated), &s
}

func (b *Bot) recheck(ctx context.Context, chatID int64, edit bool) (string, *screen) {
	if !edit {
		return b.words(ctx).T(texts.NoPermission), nil
	}
	if _, err := b.reg.Recheck(ctx, chatID); err != nil {
		b.log.Info("re-checking a channel", "chat", chatID, "err", err)
		return b.words(ctx).T(texts.Busy), nil
	}
	s := b.channelScreen(ctx, chatID, edit)
	return b.words(ctx).T(texts.Updated), &s
}
