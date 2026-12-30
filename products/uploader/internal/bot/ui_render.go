package bot

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
)

// The bot-side half of the UI kit (internal/bot/ui): rendering a Screen, the
// typed-input step (ui_input.go) and the stale-button answer (ui_stale.go).

// Reply shows text with an inline keyboard: it edits message editMsg when it
// is not 0, falls back to a new message when the edit fails, and resends as
// plain text when Telegram rejects the HTML. It makes *Bot a ui.Replier.
func (b *Bot) Reply(ctx context.Context, chat, editMsg int64, text string, kb *tg.InlineKeyboardMarkup) {
	b.reply(ctx, chat, editMsg, text, kb)
}

// Render shows a kit Screen (edit-then-send, see Reply) and returns the id of
// the message that now shows it (0 when nothing could be sent). Menus pass the
// id of the pressed button's message so there is one live menu message;
// results and receipts pass 0 for a new message.
func (b *Bot) Render(ctx context.Context, chat, editMsg int64, s ui.Screen) int64 {
	return b.replyID(ctx, chat, editMsg, s.Text, s.Markup())
}
