package ui

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Replier is what Render needs from the bot: send text with a keyboard, or
// edit message editMsg when it is not 0. *bot.Bot satisfies it through its
// Reply method, which edits first, falls back to a new message, and resends as
// plain text when Telegram refuses the HTML (so an admin never gets silence).
type Replier interface {
	Reply(ctx context.Context, chat, editMsg int64, text string, kb *tg.InlineKeyboardMarkup)
}

// Render shows s: editMsg != 0 edits that message (the menu stays one
// message), 0 sends a new one (results, receipts, notices).
func Render(ctx context.Context, r Replier, chat, editMsg int64, s Screen) {
	r.Reply(ctx, chat, editMsg, s.Text, s.Markup())
}
