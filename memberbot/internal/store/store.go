// Package store is memberbotd's small database: the bots the operator added,
// the record of every change, and the chats the pool is asked about. Tokens
// arrive here already sealed.
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The actions an audit line names.
const (
	ActionAdd        = "add"
	ActionRemove     = "remove"
	ActionTest       = "test"
	ActionSuggestOn  = "suggest_on"
	ActionSuggestOff = "suggest_off"
	ActionProbe      = "probe"
)

var (
	// ErrExists is returned when the bot is already in the pool.
	ErrExists = errors.New("store: that bot is already in the pool")
	// ErrNotFound is returned when no added bot has the id.
	ErrNotFound = errors.New("store: no such bot")
)

// Bot is one added bot.
type Bot struct {
	ID       int64
	Username string
	Token    []byte // sealed
	Suggest  bool
}

// Store is the database.
type Store struct{ pool *pgxpool.Pool }

// Open connects with the application's login.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if _, err := pool.Exec(ctx, `select 1 from pool_bots limit 0`); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: the schema is not there (run `memberbotd migrate`): %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases the connections.
func (s *Store) Close() { s.pool.Close() }

// Bots are the added bots that were not removed, oldest first.
func (s *Store) Bots(ctx context.Context) ([]Bot, error) {
	rows, err := s.pool.Query(ctx, `select bot_id, username, token, suggest from pool_bots where removed_at is null order by added_at, bot_id`)
	if err != nil {
		return nil, fmt.Errorf("store: bots: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Bot])
	if err != nil {
		return nil, fmt.Errorf("store: bots: %w", err)
	}
	return out, nil
}

// Add stores a bot, or brings back a removed one. ErrExists if it is in use.
func (s *Store) Add(ctx context.Context, actor int64, b Bot) error {
	return s.change(ctx, actor, ActionAdd, b.ID, ErrExists, `
		insert into pool_bots (bot_id, username, token, added_by) values ($1, $2, $3, $4)
		on conflict (bot_id) do update set username = excluded.username, token = excluded.token, suggest = true,
		    added_by = excluded.added_by, added_at = now(), removed_by = null, removed_at = null
		where pool_bots.removed_at is not null
		returning username`, b.ID, b.Username, b.Token, actor)
}

// Remove wipes a bot's token and marks who took it out.
func (s *Store) Remove(ctx context.Context, actor, id int64) error {
	return s.change(ctx, actor, ActionRemove, id, ErrNotFound, `
		with forgotten as (delete from pool_roles where bot_id = $1::bigint)
		update pool_bots set token = null, removed_by = $2, removed_at = now()
		where bot_id = $1::bigint and removed_at is null returning username`, id, actor)
}

// SetSuggest turns "offered to advertisers" on or off.
func (s *Store) SetSuggest(ctx context.Context, actor, id int64, on bool) error {
	action := ActionSuggestOff
	if on {
		action = ActionSuggestOn
	}
	return s.change(ctx, actor, action, id, ErrNotFound, `
		update pool_bots set suggest = $2 where bot_id = $1 and removed_at is null returning username`, id, on)
}

// change is one write and its audit line, together or not at all. The write
// returns the bot's name; no row means none.
func (s *Store) change(ctx context.Context, actor int64, action string, id int64, none error, sql string, args ...any) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var name string
		if err := tx.QueryRow(ctx, sql, args...).Scan(&name); err != nil {
			return err
		}
		return line(ctx, tx, actor, action, id, name)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return none
	case err != nil:
		return fmt.Errorf("store: %s: %w", action, err)
	}
	return nil
}

// Audit records an action that changed nothing, such as a test.
func (s *Store) Audit(ctx context.Context, actor int64, action string, id int64, username string) error {
	return line(ctx, s.pool, actor, action, id, username)
}

type execer interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

func line(ctx context.Context, q execer, actor int64, action string, id int64, username string) error {
	_, err := q.Exec(ctx, `insert into pool_audit (actor, action, bot_id, username) values ($1, $2, $3, $4)`, actor, action, id, username)
	if err != nil {
		return fmt.Errorf("store: audit: %w", err)
	}
	return nil
}

// Demanded records that caller asked about a chat.
func (s *Store) Demanded(ctx context.Context, chat int64, caller string, at time.Time) error {
	_, err := s.pool.Exec(ctx, `
		insert into pool_demand (chat_id, caller, last_at) values ($1, $2, $3)
		on conflict (chat_id, caller) do update set last_at = greatest(pool_demand.last_at, excluded.last_at)`, chat, caller, at)
	if err != nil {
		return fmt.Errorf("store: demand: %w", err)
	}
	return nil
}

// Demand is who asked about which chat since then.
type Demand struct {
	Chat   int64
	Caller string
}

// DemandSince lists the demand, the newest first, at most limit rows.
func (s *Store) DemandSince(ctx context.Context, since time.Time, limit int) ([]Demand, error) {
	rows, err := s.pool.Query(ctx, `select chat_id, caller from pool_demand where last_at >= $1 order by last_at desc limit $2`, since, limit)
	if err != nil {
		return nil, fmt.Errorf("store: demand: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Demand])
	if err != nil {
		return nil, fmt.Errorf("store: demand: %w", err)
	}
	return out, nil
}
