package bot

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/emojilib"
)

// keepEmoji feeds the library from admins' messages. The bot answers
// everybody, so who sent it is asked only when it carries a custom emoji.
func (b *Bot) keepEmoji(ctx context.Context, m *tg.Message) {
	if b.emoji == nil || !emojilib.Carries(m) {
		return
	}
	if _, err := b.store.Admin(ctx, m.From.ID); err == nil {
		b.emoji.Keeps(ctx, b.tg, "fa", m)
	}
}
