package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Post is a message a poster bot made for an instance.
type Post struct {
	Instance string
	Bot      int64
	Chat     int64
	Message  int64
	Media    bool
}

// SavePost records a post, so only its instance may change it.
func (s *Store) SavePost(ctx context.Context, p Post) error {
	_, err := s.pool.Exec(ctx, `insert into poster_posts (chat_id, message_id, instance, bot_id, has_media)
		values ($1, $2, $3, $4, $5) on conflict do nothing`, p.Chat, p.Message, p.Instance, p.Bot, p.Media)
	return wrap("save post", err)
}

// PostOf finds a post of this instance that was not deleted; ErrNotFound for
// anybody else's.
func (s *Store) PostOf(ctx context.Context, instance string, chat, message int64) (Post, error) {
	p := Post{Instance: instance, Chat: chat, Message: message}
	err := s.pool.QueryRow(ctx, `select bot_id, has_media from poster_posts
		where chat_id = $1 and message_id = $2 and instance = $3 and deleted_at is null`, chat, message, instance).Scan(&p.Bot, &p.Media)
	if errors.Is(err, pgx.ErrNoRows) {
		return Post{}, ErrNotFound
	}
	return p, wrap("post", err)
}

// Deleted marks a post gone.
func (s *Store) Deleted(ctx context.Context, chat, message int64) error {
	_, err := s.pool.Exec(ctx, `update poster_posts set deleted_at = now() where chat_id = $1 and message_id = $2`, chat, message)
	return wrap("deleted post", err)
}

// PostsSince counts a bot's posts after a moment: its load.
func (s *Store) PostsSince(ctx context.Context, since time.Time) (map[int64]int, error) {
	rows, err := s.pool.Query(ctx, `select bot_id, count(*) from poster_posts where created_at > $1 group by bot_id`, since)
	if err != nil {
		return nil, wrap("post counts", err)
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, wrap("post counts", err)
		}
		out[id] = n
	}
	return out, wrap("post counts", rows.Err())
}

// Begin claims a request id. A new claim is (nil, true). A finished request
// returns its stored reply. One still open returns (nil, false); when it is
// older than stale it can no longer be running and stays unresolved.
func (s *Store) Begin(ctx context.Context, instance, id string) (reply []byte, fresh bool, age time.Duration, err error) {
	tag, err := s.pool.Exec(ctx, `insert into poster_requests (instance, request_id) values ($1, $2) on conflict do nothing`, instance, id)
	if err != nil {
		return nil, false, 0, wrap("begin request", err)
	}
	if tag.RowsAffected() == 1 {
		return nil, true, 0, nil
	}
	var at time.Time
	err = s.pool.QueryRow(ctx, `select reply, created_at from poster_requests where instance = $1 and request_id = $2`, instance, id).Scan(&reply, &at)
	if err != nil {
		return nil, false, 0, wrap("begin request", err)
	}
	return reply, false, time.Since(at), nil
}

// Finish stores the reply of a claimed request.
func (s *Store) Finish(ctx context.Context, instance, id string, reply []byte) error {
	_, err := s.pool.Exec(ctx, `update poster_requests set reply = $3 where instance = $1 and request_id = $2`, instance, id, reply)
	return wrap("finish request", err)
}

// Release forgets a claim whose request certainly posted nothing.
func (s *Store) Release(ctx context.Context, instance, id string) error {
	_, err := s.pool.Exec(ctx, `delete from poster_requests where instance = $1 and request_id = $2 and reply is null`, instance, id)
	return wrap("release request", err)
}

// Code is a start link waiting for its person.
type Code struct {
	Instance string
	User     int64
	Bot      int64
	Content  []byte
	Expires  time.Time
}

// SaveCode stores a code by its hash, and drops codes long expired.
func (s *Store) SaveCode(ctx context.Context, hash []byte, c Code) error {
	if _, err := s.pool.Exec(ctx, `delete from poster_codes where expires_at < now() - interval '1 day'`); err != nil {
		return wrap("save code", err)
	}
	_, err := s.pool.Exec(ctx, `insert into poster_codes (code_hash, instance, user_id, bot_id, content, expires_at)
		values ($1, $2, $3, $4, $5, $6)`, hash, c.Instance, c.User, c.Bot, c.Content, c.Expires)
	return wrap("save code", err)
}

// TakeCode uses a code: only its person, on its bot, once, before it expires.
// Anything else is ErrNotFound, which says nothing about why.
func (s *Store) TakeCode(ctx context.Context, hash []byte, user, bot int64, now time.Time) (Code, error) {
	c := Code{User: user, Bot: bot}
	err := s.pool.QueryRow(ctx, `update poster_codes set used_at = $4 where code_hash = $1 and user_id = $2 and bot_id = $3
		and used_at is null and expires_at > $4 returning instance, content, expires_at`, hash, user, bot, now).
		Scan(&c.Instance, &c.Content, &c.Expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return Code{}, ErrNotFound
	}
	return c, wrap("take code", err)
}
