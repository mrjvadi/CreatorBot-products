// Package store is mediaarchive's database: sources, the pipeline of items,
// the catalog of assets, settings and the audit trail. SQL lives here and
// nowhere else.
package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound — the row does not exist.
var ErrNotFound = errors.New("store: not found")

// ErrConflict — something equivalent exists already.
var ErrConflict = errors.New("store: conflicts with what is stored")

// Store is the database handle.
type Store struct{ pool *pgxpool.Pool }

// New wraps a pool.
func New(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Open connects with dsn.
func Open(ctx context.Context, dsn string) (*Store, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		// pgx errors can echo the DSN; say only what failed.
		return nil, errors.New("store: cannot open the connection pool (check MEDIAARCHIVE_DSN)")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("store: the database does not answer")
	}
	return &Store{pool: pool}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Ping checks the database answers.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func wrap(op string, err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("%s: %w", op, ErrNotFound)
	}
	return fmt.Errorf("%s: %w", op, err)
}

// inTx runs fn in a transaction, committing when it returns nil.
func (s *Store) inTx(ctx context.Context, op string, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap(op, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return wrap(op, err)
	}
	return wrap(op, tx.Commit(ctx))
}

// Get and set simple settings.

// Setting returns a setting, "" when unset.
func (s *Store) Setting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.pool.QueryRow(ctx, `select value from settings where key = $1`, key).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return v, wrap("setting", err)
}

// SetSetting stores a setting.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.pool.Exec(ctx, `insert into settings (key, value) values ($1, $2)
		on conflict (key) do update set value = excluded.value`, key, value)
	return wrap("set setting", err)
}

// Audit records what an operator did.
func (s *Store) Audit(ctx context.Context, actor int64, action, subject, detail string) error {
	_, err := s.pool.Exec(ctx, `insert into audit (actor, action, subject, detail) values ($1, $2, $3, $4)`,
		actor, action, subject, detail)
	return wrap("audit", err)
}

// AuditCount counts audit rows for an action (tests and stats).
func (s *Store) AuditCount(ctx context.Context, action string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from audit where action = $1`, action).Scan(&n)
	return n, wrap("audit count", err)
}
