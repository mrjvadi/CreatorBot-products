package store

import (
	"context"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/broadcast"
)

// ── broadcasts ─────────────────────────────────────────────────────────────

// Broadcasts are kit/broadcast's Feed over this store's tables; the names here
// are the ones the bot and the panel use.
type (
	Broadcast              = broadcast.Post
	BroadcastOptions       = broadcast.DraftOptions
	PendingBroadcastDelete = broadcast.PendingDelete
	broadcastFeed          = broadcast.Feed
)

// The kinds.
const (
	KindText    = broadcast.KindText
	KindCopy    = broadcast.KindCopy
	KindForward = broadcast.KindForward
	KindCode    = broadcast.KindCode
)

// The statuses.
const (
	BroadcastAwaiting  = broadcast.PostAwaiting
	BroadcastReady     = broadcast.PostReady
	BroadcastQueued    = broadcast.PostQueued
	BroadcastRunning   = broadcast.PostRunning
	BroadcastPaused    = broadcast.PostPaused
	BroadcastDone      = broadcast.PostDone
	BroadcastCancelled = broadcast.PostCancelled
	BroadcastFailed    = broadcast.PostFailed

	// MaxBroadcastText is Telegram's limit for one message.
	MaxBroadcastText = broadcast.MaxText

	// DraftTTL is how long a draft waits for the admin's message before it
	// stops swallowing what they type.
	DraftTTL = broadcast.DraftTTL
)

// reachableUsers is who a broadcast goes to.
const reachableUsers = `select telegram_id from users where not placeholder and blocked_at is null and banned_at is null`

func newFeed(pool *pgxpool.Pool, audit func(ctx context.Context, action string, id int64, detail string)) *broadcast.Feed {
	return broadcast.NewFeed(broadcast.FeedConfig{
		DB: pool, Recipients: reachableUsers, Invalid: ErrInvalid, NotFound: ErrNotFound, Wrap: wrap, Audit: audit,
		CodeName: `coalesce((select c.slug from codes c where c.id = broadcasts.code_id), '')`,
	})
}

// PendingCounts is how much deferred work is waiting: for the status page.
type PendingCounts struct {
	AutoDeletes      int // deliveries due for deletion now
	BroadcastDeletes int // broadcast messages due for deletion now
	OpenBroadcasts   int // queued or running
}

// PendingCounts counts.
func (s *Store) PendingCounts(ctx context.Context) (PendingCounts, error) {
	var p PendingCounts
	err := s.pool.QueryRow(ctx, `
		select (select count(*)`+pendingDeleteFrom+`),
		       (select count(*) from broadcast_messages where deleted_at is null and delete_at <= now()),
		       (select count(*) from broadcasts where status in ('queued', 'running'))`).
		Scan(&p.AutoDeletes, &p.BroadcastDeletes, &p.OpenBroadcasts)
	return p, wrap("pending counts", err)
}
