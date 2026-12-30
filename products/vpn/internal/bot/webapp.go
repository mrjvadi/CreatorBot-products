package bot

// What the customer web app shares with the bot (package webapp): the forced
// join, the word after a receipt, and the two buttons that open the app.

import (
	"context"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// menuEvery is how often the chat menu button is matched to the switch.
const menuEvery = time.Minute

// appButton is the declared button that opens the web app.
const appButton = "menu.web_app"

// MenuSetter is the part of the Bot API that owns the chat menu button.
type MenuSetter interface {
	SetChatMenuButton(ctx context.Context, b tg.MenuButton) error
	GetChatMenuButton(ctx context.Context) (tg.MenuButton, error)
}

// Join is a channel still to be joined.
type Join struct{ Title, URL string }

// Locked applies the forced join to an action of the web app, exactly as to a
// press in the bot: a purchase is locked in both scopes, the rest only when the
// whole bot is. Actions the bot never locks must not ask.
func (b *Bot) Locked(ctx context.Context, user int64, purchase bool) ([]Join, bool, error) {
	level := anything
	if purchase {
		level = buying
	}
	res, locked, err := b.wallFor(ctx, user, level)
	if err != nil || !locked {
		return []Join{}, locked, err
	}
	out := []Join{}
	for _, line := range b.channelButtons(ctx, res).InlineKeyboard {
		for _, button := range line {
			if button.URL != "" {
				out = append(out, Join{Title: button.Text, URL: button.URL})
			}
		}
	}
	return out, true, nil
}

// ReceiptReceived tells the payer their receipt is being checked, and keeps
// that message so the decision can edit it.
func (b *Bot) ReceiptReceived(ctx context.Context, user int64, p store.Payment) {
	b.receiptReceived(b.about(ctx, user), user, 0, p)
}

func (b *Bot) receiptReceived(ctx context.Context, chat, msg int64, p store.Payment) {
	key := "receipt.received"
	if p.ReceiptFile == "" { // a wallet-address payment: its proof is the transaction
		key = "pay.hash_received"
	}
	m, err := b.post(ctx, chat, msg, nil, "\n", say(key, "payment", p.Code))
	if err != nil {
		b.log.Info("send failed", "chat", chat, "err", err)
		return
	}
	if err := b.st.RecordPaymentMessage(ctx, p.ID, userMessage(chat, m.MessageID)); err != nil {
		b.log.Warn("payment message not recorded", "payment", p.ID, "err", err)
	}
}

// appURL is where the web app is, "" while it is not offered.
func (b *Bot) appURL(ctx context.Context) string {
	if b.cfg.WebApp == nil {
		return ""
	}
	return b.cfg.WebApp(ctx)
}

// webAppSlot is the start menu's button that opens the app; empty while the
// app is not offered or the owner hid it.
func (b *Bot) webAppSlot(ctx context.Context) bottext.Slot {
	url := b.appURL(ctx)
	if url == "" {
		return bottext.Slot{}
	}
	slot := b.btn(ctx, appButton, "")
	if slot.Button.Text != "" {
		slot.Button = tg.InlineKeyboardButton{Text: slot.Button.Text, Style: botkit.StylePrimary, WebApp: &tg.WebAppInfo{URL: url}}
	}
	return slot
}

// WatchMenuButton keeps the chat menu button on the web app while it is
// offered and back on the default otherwise, until ctx ends.
func (b *Bot) WatchMenuButton(ctx context.Context) {
	if b.cfg.Menu == nil {
		return
	}
	var set tg.MenuButton
	tick := time.NewTicker(menuEvery)
	defer tick.Stop()
	for {
		set = b.syncMenuButton(ctx, set)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// syncMenuButton sets the button when what is wanted differs from last (the
// zero value: nothing known yet) and returns what is now in force.
func (b *Bot) syncMenuButton(ctx context.Context, last tg.MenuButton) tg.MenuButton {
	want := tg.MenuButton{Type: tg.MenuDefault}
	if url := b.appURL(ctx); url != "" {
		label, _ := b.words.Label(ctx, appButton)
		want = tg.MenuButton{Type: tg.MenuWebApp, Text: label, WebApp: &tg.WebAppInfo{URL: url}}
	}
	if sameMenu(want, last) {
		return last
	}
	if want.Type == tg.MenuDefault && last.Type == "" {
		// Nothing of ours to undo: a button the owner set at BotFather stays.
		now, err := b.cfg.Menu.GetChatMenuButton(ctx)
		if err != nil {
			b.log.Warn("menu button unreadable", "err", err)
			return last
		}
		if now.WebApp == nil || !strings.HasSuffix(now.WebApp.URL, AppPath) {
			return want
		}
	}
	if err := b.cfg.Menu.SetChatMenuButton(ctx, want); err != nil {
		b.log.Warn("menu button not set", "err", err)
		return last
	}
	return want
}

// AppPath is where the web app lives on the public address.
const AppPath = "/app/"

func sameMenu(a, b tg.MenuButton) bool {
	return a.Type == b.Type && a.Text == b.Text && (a.WebApp == nil) == (b.WebApp == nil) &&
		(a.WebApp == nil || a.WebApp.URL == b.WebApp.URL)
}

// About is ctx carrying the customer's name and the language they read.
func (b *Bot) About(ctx context.Context, user int64) context.Context { return b.about(ctx, user) }
