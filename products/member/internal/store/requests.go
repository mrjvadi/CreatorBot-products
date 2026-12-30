package store

import (
	"context"
	"time"
)

// AddRequest remembers that a user asked to join. It reports whether this is
// a new request (a user asking twice is one request: the counter counts once).
func (s *Store) AddRequest(ctx context.Context, chatID, userID int64, at time.Time, linkName string) (bool, error) {
	var inserted bool
	err := s.pool.QueryRow(ctx, `insert into join_requests (chat_id, user_id, at, link_name) values ($1, $2, $3, $4)
		on conflict (instance_id, chat_id, user_id) do update set at = excluded.at, link_name = excluded.link_name
		returning (xmax = 0)`, chatID, userID, at, linkName).Scan(&inserted)
	return inserted, wrap("add request", err)
}

// HasRequest reports whether the user has a request made after 'since'.
func (s *Store) HasRequest(ctx context.Context, chatID, userID int64, since time.Time) (bool, error) {
	var has bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from join_requests where chat_id = $1 and user_id = $2 and at > $3)`,
		chatID, userID, since).Scan(&has)
	return has, wrap("has request", err)
}

// DropRequest forgets a request; no request is fine.
func (s *Store) DropRequest(ctx context.Context, chatID, userID int64) error {
	_, err := s.pool.Exec(ctx, `delete from join_requests where chat_id = $1 and user_id = $2`, chatID, userID)
	return wrap("drop request", err)
}

// PurgeRequests forgets every request made before 'before'.
func (s *Store) PurgeRequests(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `delete from join_requests where at <= $1`, before)
	return tag.RowsAffected(), wrap("purge requests", err)
}

// RequestLink is the name of the link a pending request came through.
func (s *Store) RequestLink(ctx context.Context, chatID, userID int64) (string, error) {
	var name string
	err := s.pool.QueryRow(ctx, `select link_name from join_requests where chat_id = $1 and user_id = $2`, chatID, userID).Scan(&name)
	return name, wrap("request link", err)
}
