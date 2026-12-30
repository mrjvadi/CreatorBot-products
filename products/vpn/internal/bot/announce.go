package bot

import (
	"context"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// broadcastSource takes an admin's message as the one their waiting copy or
// forward draft sends; the panel then shows it and asks for the go.
func (b *Bot) broadcastSource(r req, m *tg.Message) bool {
	if strings.HasPrefix(m.Text, "/") {
		return false
	}
	if _, err := b.st.Admin(r.ctx, r.user); err != nil {
		return false
	}
	taken, err := b.st.TakeBroadcastSource(r.ctx, r.user, r.chat, m.MessageID, preview(r.ctx, m))
	if err != nil {
		b.log.Warn("broadcast source", "user", r.user, "err", err)
		return false
	}
	if taken {
		_ = b.flows.Clear(r.ctx, r.user)
		b.show(r, bottext.NewKeyboard("broadcast_received"), say("broadcast.received"))
	}
	return taken
}

// preview is the line the list shows for a copied or forwarded message.
func preview(ctx context.Context, m *tg.Message) string {
	for _, s := range []string{m.Text, m.Caption} {
		if s != "" {
			return s
		}
	}
	return lang.T(ctx, "value.media")
}
