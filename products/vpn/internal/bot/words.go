package bot

// Every message a customer reads goes through botcopy: the owner's text, or
// the default when Telegram refuses it.

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// part is one declared text of a message, or lines built from data (raw).
type part struct {
	key string
	v   bottext.Values
	raw string
}

// say is a part with its values as name, value pairs.
func say(key string, kv ...string) part {
	v := bottext.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		v[kv[i]] = kv[i+1]
	}
	return part{key: key, v: v}
}

// about puts the name and the language of the customer a message is for into
// ctx.
func (b *Bot) about(ctx context.Context, user int64) context.Context {
	first, username, err := b.st.Greeting(ctx, user)
	if err != nil {
		b.log.Debug("no name for a text", "user", user, "err", err)
	}
	return b.speaking(botcopy.WithPerson(ctx, first, username), user)
}

// values fills {balance} beside what the part brings.
func (b *Bot) values(ctx context.Context, user int64, own bottext.Values) bottext.Values {
	out := bottext.Values{}
	for k, v := range own {
		out[k] = v
	}
	if _, set := out["balance"]; !set {
		out["balance"] = b.balanceText(ctx, user)
	}
	return out
}

func (b *Bot) balanceText(ctx context.Context, user int64) string {
	bals, err := b.st.WalletBalances(ctx, user)
	if err != nil {
		b.log.Warn("balance unreadable", "user", user, "err", err)
		return "—"
	}
	if len(bals) == 0 {
		cur, _ := b.sales.PrimaryCurrency(ctx)
		return texts.Money(ctx, 0, cur)
	}
	cur := make([]string, 0, len(bals))
	for c := range bals {
		cur = append(cur, c)
	}
	sort.Strings(cur)
	for i, c := range cur {
		cur[i] = texts.Money(ctx, bals[c], c)
	}
	return strings.Join(cur, lang.T(ctx, "value.list_separator"))
}

func (b *Bot) html(ctx context.Context, chat int64, p part) string {
	if p.key == "" {
		return p.raw
	}
	return b.words.HTML(ctx, chat, p.key, b.values(ctx, chat, p.v))
}

// compose joins the parts into one message.
func (b *Bot) compose(ctx context.Context, chat int64, sep string, parts []part) string {
	out := make([]string, len(parts))
	for i, p := range parts {
		out[i] = b.html(ctx, chat, p)
	}
	return strings.Join(out, sep)
}

// put edits message msg, or sends a fresh one when there is none to edit.
func (b *Bot) put(ctx context.Context, chat, msg int64, html string, kb *bottext.Keyboard) (tg.Message, error) {
	if msg != 0 {
		if err := b.tg.EditMessageText(ctx, chat, msg, html, b.words.Markup(ctx, kb)); err == nil || isNotModified(err) {
			return tg.Message{MessageID: msg}, nil
		}
	}
	return b.tg.SendMessage(ctx, chat, html, b.words.Markup(ctx, kb))
}

// post puts a message made of parts on a chat. One text falls back to its
// default when refused; several that Telegram will not take together (too
// long, mostly) are sent one by one, each with its own fallback.
func (b *Bot) post(ctx context.Context, chat, msg int64, kb *bottext.Keyboard, sep string, parts ...part) (m tg.Message, err error) {
	if len(parts) > 1 {
		m, err = b.put(ctx, chat, msg, b.compose(ctx, chat, sep, parts), kb)
		var api *tg.APIError
		if !errors.As(err, &api) || api.Code != 400 {
			return m, err
		}
		msg = 0
	}
	for i, p := range parts {
		keys := kb
		if i < len(parts)-1 {
			keys = nil
		}
		if p.key == "" {
			m, err = b.put(ctx, chat, msg, p.raw, keys)
		} else {
			err = b.words.Send(ctx, p.key, b.words.Values(ctx, chat, b.values(ctx, chat, p.v)), func(html string) error {
				var serr error
				m, serr = b.put(ctx, chat, msg, html, keys)
				return serr
			})
		}
		if err != nil {
			return m, err
		}
	}
	return m, nil
}

// show edits the message a button sits on, or sends a fresh one.
func (b *Bot) show(r req, kb *bottext.Keyboard, parts ...part) {
	if _, err := b.post(r.ctx, r.chat, r.msg, kb, "\n", parts...); err != nil {
		b.log.Info("send failed", "chat", r.chat, "err", err)
	}
}

// btn is a declared button with the owner's label; hidden ones come back
// empty and the keyboard leaves them out. The action is always ours.
func (b *Bot) btn(ctx context.Context, key, data string) bottext.Slot {
	label, visible := b.words.Label(ctx, key)
	if !visible {
		return bottext.Slot{}
	}
	return bottext.Slot{Key: key, Button: botkit.Btn(label, data)}
}

// listed is a button of a list built from data.
func listed(label, data string) bottext.Slot {
	return bottext.Slot{Button: botkit.Btn(label, data)}
}

// styled colours a button that is shown.
func styled(btn bottext.Slot, style string) bottext.Slot {
	if btn.Button.Text != "" {
		btn.Button.Style = style
	}
	return btn
}

// kbOf is a keyboard of a declared screen ("" for none) with one row.
func kbOf(screen string, btns ...bottext.Slot) *bottext.Keyboard {
	return bottext.NewKeyboard(screen).Row(btns...)
}

// homeKb is «🏠 منوی اصلی» alone.
func (b *Bot) homeKb(ctx context.Context, screen string) *bottext.Keyboard {
	return kbOf(screen, b.btn(ctx, "nav.home", "h"))
}

// backKb is «↩️ بازگشت» alone.
func (b *Bot) backKb(ctx context.Context, screen, data string) *bottext.Keyboard {
	return kbOf(screen, b.btn(ctx, "nav.back", data))
}

// mineKb leads to the customer's services or home.
func (b *Bot) mineKb(ctx context.Context, screen string) *bottext.Keyboard {
	return kbOf(screen, b.btn(ctx, "menu.services", "m:l:0"), b.btn(ctx, "nav.home", "h"))
}

// oops says something went wrong, with the number the log can be searched by.
func (b *Bot) oops(r req, err error) {
	id := botkit.NewCorrelationID()
	b.log.Error("request failed", "correlation_id", id, "user", r.user, "err", err)
	b.show(r, b.homeKb(r.ctx, ""), say("error.oops", "code", id))
}
