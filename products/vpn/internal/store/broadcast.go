package store

import (
	"context"
	"errors"

	"github.com/mrjvadi/products/kit/broadcast"
)

// The audiences of a broadcast.
const (
	AudienceAll     = "all"
	AudienceActive  = "active"
	AudienceExpired = "expired"
	AudienceNever   = "never"
)

// Audiences lists the names in the order they are offered.
func Audiences() []string {
	return []string{AudienceAll, AudienceActive, AudienceExpired, AudienceNever}
}

const (
	// a bought (or given) service; a free trial is not one
	paid     = `select 1 from services s where s.instance_id = u.instance_id and s.user_id = u.telegram_id and not s.is_trial`
	liveOnes = paid + ` and s.status in ('active', 'on_hold', 'disabled')`
	bought   = `select 1 from orders o where o.instance_id = u.instance_id and o.user_id = u.telegram_id
		and o.kind = 'buy' and o.status = 'fulfilled'`
)

// recipients is who a post reaches: reachable customers (not stopped by an
// admin, the bot not blocked) in the post's audience. A broadcast the previous
// release made keeps its frozen list: only the people still pending in it.
const recipients = `select u.telegram_id from users u
	where not u.blocked and u.bot_blocked_at is null
	and case post.audience
		when 'all' then true
		when 'active' then exists (` + paid + ` and s.status in ('active', 'on_hold'))
		when 'expired' then exists (` + paid + `) and not exists (` + liveOnes + `)
		when 'never' then not exists (` + paid + `) and not exists (` + bought + `)
		else false end
	and (post.legacy_id is null or exists (select 1 from broadcast_recipients r
		where r.broadcast_id = post.legacy_id and r.telegram_id = u.telegram_id and r.state = 'pending'))`

// KnownAudience reports whether name is one of Audiences.
func KnownAudience(name string) bool {
	for _, a := range Audiences() {
		if a == name {
			return true
		}
	}
	return false
}

// Broadcasts is this instance's broadcasts, kit's Feed over "posts".
func (s *Store) Broadcasts() *broadcast.Feed {
	return broadcast.NewFeed(broadcast.FeedConfig{DB: s.pool, Table: "posts", Segmented: true, Recipients: recipients,
		Invalid: broadcast.ErrInvalid, NotFound: broadcast.ErrNotFound})
}

// CountAudience is how many people an audience holds now.
func (s *Store) CountAudience(ctx context.Context, name string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from (select $1::text audience, null::bigint legacy_id) post,
		lateral (`+recipients+`) a`, name).Scan(&n)
	return n, wrap("count audience", err)
}

// BroadcastBusy reports whether a broadcast is being sent or waits to be.
func (s *Store) BroadcastBusy(ctx context.Context) (bool, error) {
	var busy bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from posts where status in ('queued', 'running'))`).Scan(&busy)
	return busy, wrap("broadcast busy", err)
}

// TakeBroadcastSource gives the admin's waiting copy or forward draft the
// message they just sent; false when none is waiting.
func (s *Store) TakeBroadcastSource(ctx context.Context, admin, chat, message int64, preview string) (bool, error) {
	_, err := s.Broadcasts().AttachBroadcastSource(ctx, admin, chat, message, preview)
	if errors.Is(err, broadcast.ErrNotFound) {
		return false, nil
	}
	return err == nil, err
}

// MarkBotBlocked remembers that the customer blocked the bot.
func (s *Store) MarkBotBlocked(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update users set bot_blocked_at = now() where telegram_id = $1 and bot_blocked_at is null`, id)
	return wrap("mark bot blocked", err)
}

// Seen records that the customer just used the bot: they can be reached again.
func (s *Store) Seen(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update users set last_seen_at = now(), bot_blocked_at = null where telegram_id = $1`, id)
	return wrap("seen", err)
}
