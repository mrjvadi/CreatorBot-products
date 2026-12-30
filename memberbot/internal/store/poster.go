package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Chat is a chat a poster bot knows it is in.
type Chat struct {
	Bot      int64
	ID       int64
	Type     string
	Title    string
	Username string
	CanPost  bool
	AddedBy  int64
}

// SaveChat records the bot's standing in a chat; who added it is kept from the
// first time.
func (s *Store) SaveChat(ctx context.Context, c Chat) error {
	_, err := s.pool.Exec(ctx, `insert into poster_chats (bot_id, chat_id, type, title, username, can_post, added_by)
		values ($1, $2, $3, $4, $5, $6, $7) on conflict (bot_id, chat_id) do update set type = $3, title = $4,
		username = $5, can_post = $6, updated_at = now()`, c.Bot, c.ID, c.Type, c.Title, c.Username, c.CanPost, c.AddedBy)
	return wrap("save chat", err)
}

// ForgetChat drops a chat the bot left.
func (s *Store) ForgetChat(ctx context.Context, bot, chat int64) error {
	_, err := s.pool.Exec(ctx, `delete from poster_chats where bot_id = $1 and chat_id = $2`, bot, chat)
	return wrap("forget chat", err)
}

func (s *Store) chats(ctx context.Context, where string, arg int64) ([]Chat, error) {
	rows, err := s.pool.Query(ctx, `select bot_id, chat_id, type, title, username, can_post, added_by from poster_chats
		where `+where+` order by title, chat_id, bot_id limit 500`, arg)
	if err != nil {
		return nil, wrap("chats", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Chat])
	return out, wrap("chats", err)
}

// ChatsAddedBy are the chats a person added some poster bot to.
func (s *Store) ChatsAddedBy(ctx context.Context, user int64) ([]Chat, error) {
	return s.chats(ctx, `added_by = $1`, user)
}

// BotsIn are the poster bots known to be in a chat.
func (s *Store) BotsIn(ctx context.Context, chat int64) ([]Chat, error) {
	return s.chats(ctx, `chat_id = $1`, chat)
}

// BotChats are the chats one bot is in.
func (s *Store) BotChats(ctx context.Context, bot int64) ([]Chat, error) {
	return s.chats(ctx, `bot_id = $1`, bot)
}

// Started records that a person pressed Start on a bot.
func (s *Store) Started(ctx context.Context, bot, user int64) error {
	_, err := s.pool.Exec(ctx, `insert into poster_starts (bot_id, user_id) values ($1, $2) on conflict do nothing`, bot, user)
	return wrap("started", err)
}

// HasStarted reports whether the person pressed Start.
func (s *Store) HasStarted(ctx context.Context, bot, user int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `select exists (select 1 from poster_starts where bot_id = $1 and user_id = $2)`, bot, user).Scan(&ok)
	return ok, wrap("has started", err)
}

// Cap is what a probe found for one scope.
type Cap struct {
	Value string
	At    time.Time
}

// SaveCap records a probe: value is "yes" or "no".
func (s *Store) SaveCap(ctx context.Context, bot int64, scope, value string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `insert into poster_caps (bot_id, scope, value, checked_at) values ($1, $2, $3, $4)
		on conflict (bot_id, scope) do update set value = $3, checked_at = $4`, bot, scope, value, at)
	return wrap("save capability", err)
}

// Caps are all results, by bot and scope.
func (s *Store) Caps(ctx context.Context) (map[int64]map[string]Cap, error) {
	rows, err := s.pool.Query(ctx, `select bot_id, scope, value, checked_at from poster_caps`)
	if err != nil {
		return nil, wrap("capabilities", err)
	}
	defer rows.Close()
	out := map[int64]map[string]Cap{}
	for rows.Next() {
		var bot int64
		var scope string
		var c Cap
		if err := rows.Scan(&bot, &scope, &c.Value, &c.At); err != nil {
			return nil, wrap("capabilities", err)
		}
		if out[bot] == nil {
			out[bot] = map[string]Cap{}
		}
		out[bot][scope] = c
	}
	return out, wrap("capabilities", rows.Err())
}

// SetInstanceKey stores the hash of an instance's key, replacing the last.
func (s *Store) SetInstanceKey(ctx context.Context, instance string, hash []byte) error {
	_, err := s.pool.Exec(ctx, `insert into poster_instances (instance, key_hash) values ($1, $2)
		on conflict (instance) do update set key_hash = $2, enrolled_at = now()`, instance, hash)
	return wrap("set instance key", err)
}

// InstanceKey is the stored hash, or nil.
func (s *Store) InstanceKey(ctx context.Context, instance string) ([]byte, error) {
	var h []byte
	err := s.pool.QueryRow(ctx, `select key_hash from poster_instances where instance = $1`, instance).Scan(&h)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return h, wrap("instance key", err)
}

func wrap(what string, err error) error {
	if err != nil {
		return fmt.Errorf("store: %s: %w", what, err)
	}
	return nil
}
