package bot

// Buttons the owner added on the texts page.

import (
	"context"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// screenData is the press that opens each screen an own button may lead to
// (those botcopy declares with a Target).
var screenData = map[string]string{
	"welcome": "u:m", "help": "u:h", "support": "u:sp", "search": "u:s", "upload": "u:up",
	"wallet": "wl:h", "plans": "pay:l", "folders": "fo:o:-:0", "series_list": "sr:l", "referral": "rf:h",
}

// menuID is the menu button a declared label key is; false for an own button.
func menuID(key string) (string, bool) {
	for _, bt := range texts.Buttons {
		if texts.LabelKey(bt.ID) == key {
			return bt.ID, true
		}
	}
	return "", false
}

// ownRouted is a press on an own button as the press it stands for, so the
// switches and the routing treat it like the declared button. One that says a
// message is answered here: nil.
func (b *Bot) ownRouted(ctx context.Context, q *tg.CallbackQuery) *tg.CallbackQuery {
	a, ok := b.words.Own(ctx, q.Data)
	switch {
	case ok && a.Kind == bottext.OwnScreen:
		routed := *q
		routed.Data = screenData[a.Screen]
		return &routed
	case ok:
		b.words.Said(ctx, b.tg, b.log, q)
	default:
		b.answerStale(ctx, q)
	}
	return nil
}

// ownTyped answers the label of an own button on the keyboard under the chat
// box; false when text is not one.
func (b *Bot) ownTyped(ctx context.Context, chat, user int64, text string) bool {
	a, ok := b.words.OwnPressed(ctx, text)
	if !ok {
		return false
	}
	if a.Kind == bottext.OwnText {
		err := b.words.SayOwn(ctx, chat, a.ID, func(html string) error {
			_, err := b.tg.SendMessage(ctx, chat, html, nil)
			return err
		})
		if err != nil {
			b.log.Info("own message not sent", "user", user, "err", err)
		}
		return true
	}
	data := screenData[a.Screen]
	prefix, arg, _ := strings.Cut(data, ":")
	route, found := callbackRoutes[prefix+":"]
	if !found || b.pressOff(ctx, data) {
		b.reply(ctx, chat, 0, lang.Own.FA("bot.feature_off"), nil)
		return true
	}
	// What the press would show as a toast has no press here: it is sent.
	if ans := route.Run(ctx, b, CallbackCtx{Chat: chat, User: user, Arg: arg}); ans.Text != "" {
		b.reply(ctx, chat, 0, ans.Text, nil)
	}
	return true
}
