package bot

// Buttons the owner added on the texts page.

import (
	"context"

	"github.com/mrjvadi/products/kit/bottext"
)

// screenData is what opens each screen an own button may lead to (those
// botcopy declares with a Target).
func screenData(screen string) string {
	switch screen {
	case "home":
		return "h"
	case "locations":
		return "b:l"
	case "services":
		return "m:l:0"
	case "wallet":
		return "w:h"
	case "support":
		return "s"
	case "faq":
		return "f"
	case "referral":
		return "rf"
	}
	return ""
}

// ownScreen turns the press of an own button that opens a screen into that
// screen's own data, so the forced join and the routing treat it alike.
func (b *Bot) ownScreen(ctx context.Context, data string) string {
	if a, ok := b.words.Own(ctx, data); ok && a.Kind == bottext.OwnScreen {
		return screenData(a.Screen)
	}
	return data
}

// ownMessage answers an own button with the message the owner wrote.
func (b *Bot) ownMessage(r req, data string) {
	a, ok := b.words.Own(r.ctx, data)
	if !ok {
		b.gone(r)
		return
	}
	err := b.words.SayOwn(r.ctx, r.chat, a.ID, func(html string) error {
		_, err := b.put(r.ctx, r.chat, 0, html, b.homeKb(r.ctx, ""))
		return err
	})
	if err != nil {
		b.log.Info("own message not sent", "user", r.user, "err", err)
		b.gone(r)
	}
}
