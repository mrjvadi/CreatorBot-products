package poster

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/promo/internal/store"
)

// Counter is the one Bot API call a member count needs.
type Counter interface {
	GetChatMemberCount(ctx context.Context, chatID int64) (int, error)
}

// CountStore is what the refresh reads and writes.
type CountStore interface {
	Channels(ctx context.Context) ([]store.Channel, error)
	SetMemberCount(ctx context.Context, chatID int64, n int, at time.Time) error
}

// RefreshCounts asks Telegram how many members each healthy channel has and
// stores it, for the campaigns' minimum member count. One channel failing
// does not stop the others.
func RefreshCounts(ctx context.Context, c Counter, st CountStore, now time.Time, log *slog.Logger) {
	chs, err := st.Channels(ctx)
	if err != nil {
		log.Warn("listing channels to count", "err", err)
		return
	}
	for _, ch := range chs {
		if ctx.Err() != nil {
			return
		}
		if !ch.OK() {
			continue
		}
		n, err := c.GetChatMemberCount(ctx, ch.ChatID)
		if err != nil {
			log.Info("counting a channel's members", "chat", ch.ChatID, "err", err)
			continue
		}
		if err := st.SetMemberCount(ctx, ch.ChatID, n, now); err != nil {
			log.Warn("storing a member count", "chat", ch.ChatID, "err", err)
		}
	}
}
