package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/membership"
)

// Members decides whether a user is in a lock's chat. *memberlink.Hub
// implements it.
type Members interface {
	// Check says whether user is in chat; Unknown when nobody can tell, and
	// Unknown never lets anyone pass.
	Check(ctx context.Context, chat, user int64) membership.Result
}

var _ Members = (*memberlink.Hub)(nil)

// ownMembers is the decision with no ممبر: the bot's own view alone, as a
// bot without a bus (and the tests) use it.
func ownMembers(t Telegram, botID int64, now func() time.Time, log *slog.Logger) Members {
	return memberlink.New(memberlink.Config{Own: t, SelfID: botID, Now: now, Log: log})
}
