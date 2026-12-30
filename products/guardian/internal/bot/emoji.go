package bot

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/emojilib"
)

// keepEmoji feeds the library from admins' messages. Guardian answers
// everybody, so who sent it is asked only when it carries a custom emoji.
func (b *Bot) keepEmoji(ctx context.Context, m *tg.Message) {
	if b.cfg.Emoji == nil || !emojilib.Carries(m) {
		return
	}
	if _, err := b.st.Admin(ctx, m.From.ID); err == nil {
		b.cfg.Emoji.Keeps(ctx, b.tg, b.words(ctx).Lang.Code, m)
	}
}
