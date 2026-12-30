package store

import "context"

// ActorID is the admin WithActor put on ctx (0, false when there is none). The
// bot uses it to answer the admin who ran a command whose handler is not given
// the chat.
func ActorID(ctx context.Context) (int64, bool) {
	a, ok := actorOf(ctx)
	return a.id, ok
}
