package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/pgstore"
)

// Tokens is the saved tokens of the platform's bots, across all of them.
type Tokens struct{ pool *pgxpool.Pool }

// OpenTokens connects for the token tables.
func OpenTokens(ctx context.Context, dsn string) (*Tokens, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("store: DATABASE_URL is not usable") // the DSN holds a password
	}
	cfg.MaxConns = 4
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, pgstore.Wrap("open tokens", err)
	}
	return &Tokens{pool}, nil
}

// Close releases the connections.
func (t *Tokens) Close() { t.pool.Close() }

// Token is one bot's row. Sealed nil: nothing saved.
type Token struct {
	Bot        string
	Revision   int64
	Sealed     []byte
	BotID      int64
	Username   string
	SavedAt    time.Time // zero when never saved
	SavedBy    int64
	HasPrev    bool
	PrevSealed []byte // nil with HasPrev: the environment's token
	PrevBotID  int64
	PrevName   string
}

// Running is what one service last said it runs.
type Running struct {
	Bot, Service, Username, Problem string
	BotID, Revision                 int64
	Saved, NoEnv                    bool
	SeenAt                          time.Time
}

// Column names; the values of sealed columns are ciphertext.
const tokenColumns = `bot, revision, sealed, bot_id, username, coalesce(saved_at, '0001-01-01'::timestamptz), saved_by, has_prev, prev_sealed, prev_bot_id, prev_username` //nolint:gosec // names, not credentials

func scanToken(row pgx.Row) (Token, error) {
	var t Token
	err := row.Scan(&t.Bot, &t.Revision, &t.Sealed, &t.BotID, &t.Username, &t.SavedAt, &t.SavedBy, &t.HasPrev, &t.PrevSealed, &t.PrevBotID, &t.PrevName)
	return t, err
}

// Token is the row of bot; the zero row when it has none.
func (t *Tokens) Token(ctx context.Context, bot string) (Token, error) {
	row, err := scanToken(t.pool.QueryRow(ctx, `select `+tokenColumns+` from bot_tokens where bot = $1`, bot))
	if errors.Is(err, pgx.ErrNoRows) {
		return Token{Bot: bot}, nil
	}
	return row, pgstore.Wrap("token", err)
}

// All lists the rows that exist.
func (t *Tokens) All(ctx context.Context) ([]Token, error) {
	rows, err := t.pool.Query(ctx, `select `+tokenColumns+` from bot_tokens`)
	if err != nil {
		return nil, pgstore.Wrap("tokens", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Token, error) { return scanToken(r) })
	return out, pgstore.Wrap("tokens", err)
}

// Change is one save or return: decide gets the rows as they are, with no
// other change able to happen until the returned row is written. An error from
// decide writes nothing.
func (t *Tokens) Change(ctx context.Context, bot string, actor int64, action string,
	decide func(cur Token, others []Token) (Token, error)) error {
	return pgstore.Wrap("change token", pgx.BeginFunc(ctx, t.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtext('platformbots.tokens'))`); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `select `+tokenColumns+` from bot_tokens`)
		if err != nil {
			return err
		}
		all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Token, error) { return scanToken(r) })
		if err != nil {
			return err
		}
		cur, others := Token{Bot: bot}, []Token{}
		for _, row := range all {
			if row.Bot == bot {
				cur = row
			} else {
				others = append(others, row)
			}
		}
		next, err := decide(cur, others)
		if err != nil {
			return err
		}
		return write(ctx, tx, next, actor, action)
	}))
}

func write(ctx context.Context, tx pgx.Tx, n Token, actor int64, action string) error {
	_, err := tx.Exec(ctx, `
		insert into bot_tokens (bot, revision, sealed, bot_id, username, saved_at, saved_by, has_prev, prev_sealed, prev_bot_id, prev_username)
		values ($1, $2, $3, $4::bigint, $5, $6, $7::bigint, $8, $9, $10::bigint, $11)
		on conflict (bot) do update set revision = excluded.revision, sealed = excluded.sealed, bot_id = excluded.bot_id,
		    username = excluded.username, saved_at = excluded.saved_at, saved_by = excluded.saved_by, has_prev = excluded.has_prev,
		    prev_sealed = excluded.prev_sealed, prev_bot_id = excluded.prev_bot_id, prev_username = excluded.prev_username`,
		n.Bot, n.Revision, n.Sealed, n.BotID, n.Username, n.SavedAt, n.SavedBy, n.HasPrev, n.PrevSealed, n.PrevBotID, n.PrevName)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into bot_token_events (actor, bot, action, bot_id, username) values ($1::bigint, $2, $3, $4::bigint, $5)`,
		actor, n.Bot, action, n.BotID, n.Username)
	return err
}

// Report keeps what a service says it runs.
func (t *Tokens) Report(ctx context.Context, r Running) error {
	_, err := t.pool.Exec(ctx, `
		insert into bot_token_running (bot, service, bot_id, username, saved, revision, problem, seen_at, no_env)
		values ($1, $2, $3::bigint, $4, $5, $6, $7, $8, $9)
		on conflict (bot, service) do update set bot_id = excluded.bot_id, username = excluded.username, saved = excluded.saved,
		    revision = excluded.revision, problem = excluded.problem, seen_at = excluded.seen_at, no_env = excluded.no_env`,
		r.Bot, r.Service, r.BotID, r.Username, r.Saved, r.Revision, r.Problem, r.SeenAt, r.NoEnv)
	return pgstore.Wrap("report", err)
}

// Running lists what every service last said.
func (t *Tokens) Running(ctx context.Context) ([]Running, error) {
	rows, err := t.pool.Query(ctx, `select bot, service, bot_id, username, saved, revision, problem, seen_at, no_env from bot_token_running order by bot, service`)
	if err != nil {
		return nil, pgstore.Wrap("running", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Running, error) {
		var x Running
		err := r.Scan(&x.Bot, &x.Service, &x.BotID, &x.Username, &x.Saved, &x.Revision, &x.Problem, &x.SeenAt, &x.NoEnv)
		return x, err
	})
	return out, pgstore.Wrap("running", err)
}
