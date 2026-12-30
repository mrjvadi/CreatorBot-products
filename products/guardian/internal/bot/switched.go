package bot

import (
	"context"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/membership"
)

// Hub is everything the guardian asks of a membership view; *memberlink.Hub
// implements it.
type Hub interface {
	Members
	Verifiable(ctx context.Context, chat int64) (ok bool, how string)
	Channel(ctx context.Context, chat int64) (linkv1.Channel, bool)
	Channels(ctx context.Context) memberlink.Listing
}

// Switched is the paired ممبر's view while On, and the bot's own view alone
// while the owner has switched the ممبر off.
type Switched struct {
	Paired, Own Hub
	On          func(ctx context.Context) bool
}

func (s Switched) pick(ctx context.Context) Hub {
	if s.On(ctx) {
		return s.Paired
	}
	return s.Own
}

// Check implements Members.
func (s Switched) Check(ctx context.Context, chat, user int64) membership.Result {
	return s.pick(ctx).Check(ctx, chat, user)
}

// Verifiable says whether chat can be checked now.
func (s Switched) Verifiable(ctx context.Context, chat int64) (bool, string) {
	return s.pick(ctx).Verifiable(ctx, chat)
}

// Channel is the ممبر's entry for chat.
func (s Switched) Channel(ctx context.Context, chat int64) (linkv1.Channel, bool) {
	return s.pick(ctx).Channel(ctx, chat)
}

// Channels is what the lock picker offers.
func (s Switched) Channels(ctx context.Context) memberlink.Listing {
	return s.pick(ctx).Channels(ctx)
}
