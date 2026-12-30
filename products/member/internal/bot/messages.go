package bot

import (
	"context"
	"errors"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/updateloop"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/texts"
)

// A screen is a message and its keyboard.
type screen struct {
	text string
	kb   *tg.InlineKeyboardMarkup
}

func btn(text, data string) tg.InlineKeyboardButton {
	return tg.InlineKeyboardButton{Text: text, CallbackData: data}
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

// handleMessage answers one private message. Whatever is written, the answer
// is a screen: admins get the home or what they asked for, others one line.
func (b *Bot) handleMessage(ctx context.Context, m *tg.Message) {
	chat := m.Chat.ID
	if _, ok := b.requireAdmin(ctx, chat, m.From); !ok {
		return
	}
	b.cfg.Emoji.Keeps(ctx, b.tg, b.words(ctx).Lang.Code, m)
	p := b.words(ctx)
	switch cmd := updateloop.Command(m.Text); cmd {
	case "help":
		if !b.cfg.Features.On(ctx, settings.FeatureHelp) {
			b.show(ctx, chat, 0, screen{b.offText(ctx, m.From.ID), keyboard(navRow(p, ""))})
			return
		}
		b.show(ctx, chat, 0, screen{p.T(texts.Help), keyboard(navRow(p, ""))})
	case "lang":
		if !b.offers(ctx) {
			b.show(ctx, chat, 0, screen{b.offText(ctx, m.From.ID), keyboard(navRow(p, ""))})
			return
		}
		b.show(ctx, chat, 0, b.languageScreen(ctx))
	case "panel":
		b.show(ctx, chat, 0, b.panelScreen(ctx))
	default:
		b.show(ctx, chat, 0, b.homeScreen(ctx))
	}
}

// requireAdmin returns the admin, or has already said the polite line (M9).
func (b *Bot) requireAdmin(ctx context.Context, chat int64, from *tg.User) (admin.Admin, bool) {
	a, err := b.st.Admin(ctx, from.ID)
	switch {
	case err == nil:
		return a, true
	case errors.Is(err, store.ErrNotFound):
		if !b.cfg.Features.On(ctx, settings.FeatureStrangerReply) {
			return admin.Admin{}, false
		}
		b.sayStranger(ctx, from, func(html string) error {
			_, err := b.tg.SendMessage(ctx, chat, html, b.cfg.Words.Extra(ctx, botcopy.KeyStranger))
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
	p := b.words(ctx)
	if b.cfg.PanelURL == "" {
		return screen{p.T(texts.NoPanel), keyboard(navRow(p, ""))}
	}
	return screen{p.T(texts.Panel),
		keyboard(row(link(p.T(texts.BtnPanel), b.cfg.PanelURL, "primary")), navRow(p, ""))}
}
