package bot

import (
	"context"
	"errors"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/updateloop"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// A screen is a message and its keyboard.
type screen struct {
	text string
	kb   *tg.InlineKeyboardMarkup
}

func btn(text, data string) tg.InlineKeyboardButton {
	return tg.InlineKeyboardButton{Text: text, CallbackData: data}
}

func styled(b tg.InlineKeyboardButton, style string) tg.InlineKeyboardButton {
	b.Style = style
	return b
}

func link(text, url, style string) tg.InlineKeyboardButton {
	return tg.InlineKeyboardButton{Text: text, URL: url, Style: style}
}

func keyboard(rows ...[]tg.InlineKeyboardButton) *tg.InlineKeyboardMarkup {
	return &tg.InlineKeyboardMarkup{InlineKeyboard: rows}
}

func row(bs ...tg.InlineKeyboardButton) []tg.InlineKeyboardButton { return bs }

// navRow is the last row of every screen that is not the home.
func navRow(p texts.Printer, back string) []tg.InlineKeyboardButton {
	if back == "" || back == cbHome {
		return row(btn(p.T(texts.BtnHome), cbHome))
	}
	return row(btn(p.T(texts.BtnBack), back), btn(p.T(texts.BtnHome), cbHome))
}

// say is a screen of one message with the way back under it.
func (b *Bot) say(ctx context.Context, key, back string) screen {
	p := b.words(ctx)
	return screen{p.T(key), keyboard(navRow(p, back))}
}

// handleMessage answers one private message. Whatever is written, the answer
// is a screen: admins get the home, the wizard's next step or what they asked
// for, others one line.
func (b *Bot) handleMessage(ctx context.Context, m *tg.Message) {
	chat := m.Chat.ID
	if b.reportMessage(ctx, m) {
		return
	}
	a, ok := b.requireAdmin(ctx, chat, m.From)
	if !ok {
		return
	}
	b.cfg.Emoji.Keeps(ctx, b.tg, b.words(ctx).Lang.Code, m)
	switch updateloop.Command(m.Text) {
	case "help":
		if !b.on(ctx, texts.FeatureHelp) {
			b.show(ctx, chat, 0, b.say(ctx, texts.FeatureOff, ""))
			return
		}
		b.show(ctx, chat, 0, b.say(ctx, texts.Help, ""))
	case "report":
		if !a.Can(admin.Stats) {
			b.show(ctx, chat, 0, b.say(ctx, texts.NoPermission, ""))
			return
		}
		b.show(ctx, chat, 0, b.reportList(ctx))
	case "panel":
		b.show(ctx, chat, 0, b.panelScreen(ctx))
	case "lang":
		if b.offers(ctx) {
			b.show(ctx, chat, 0, b.languageScreen(ctx))
			return
		}
		b.show(ctx, chat, 0, b.say(ctx, texts.FeatureOff, ""))
	case "cancel":
		b.drafts.drop(ctx, m.From.ID)
		b.show(ctx, chat, 0, b.homeScreen(ctx))
	default:
		if s, handled := b.contentMessage(ctx, a, m); handled {
			b.show(ctx, chat, 0, s)
			return
		}
		if s, handled := b.typedLink(ctx, a, m); handled {
			b.show(ctx, chat, 0, s)
			return
		}
		b.show(ctx, chat, 0, b.homeScreen(ctx))
	}
}

// requireAdmin returns the admin, or has already said the polite line.
func (b *Bot) requireAdmin(ctx context.Context, chat int64, from *tg.User) (admin.Admin, bool) {
	a, err := b.st.Admin(ctx, from.ID)
	switch {
	case err == nil:
		return a, true
	case errors.Is(err, store.ErrNotFound):
		b.sayStranger(ctx, from, func(html string) error {
			_, err := b.tg.SendMessage(ctx, chat, html, b.cfg.Words.Extra(ctx, b.strangerKey(ctx)))
			return err
		})
	default:
		b.log.Warn("reading admin", "err", err)
		b.noteErr(err)
		b.show(ctx, chat, 0, screen{text: b.words(ctx).T(texts.Busy)})
	}
	return admin.Admin{}, false
}

// show sends a screen, or edits the message it came from.
func (b *Bot) show(ctx context.Context, chat, edit int64, s screen) {
	updateloop.Show(ctx, b.tg, b.log, chat, edit, s.text, s.kb)
}

func (b *Bot) panelScreen(ctx context.Context) screen {
	if b.cfg.PanelURL == "" {
		return b.say(ctx, texts.NoPanel, "")
	}
	p := b.words(ctx)
	return screen{p.T(texts.Panel), keyboard(row(link(p.T(texts.BtnPanel), b.cfg.PanelURL, "primary")), navRow(p, ""))}
}

func itoa(n int32) string { return strconv.FormatInt(int64(n), 10) }
