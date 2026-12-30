package bot

import "context"

// SweepBroadcastDeletes exposes one pass of the broadcast delete sweep.
func (b *Bot) SweepBroadcastDeletes(ctx context.Context) { b.sweepBroadcastDeletes(ctx) }

// NoRetrySlack stops tests waiting a second after every 429; it returns the
// function that puts the real value back.
func NoRetrySlack() func() {
	old := broadcastRetrySlack
	broadcastRetrySlack = 0
	return func() { broadcastRetrySlack = old }
}
