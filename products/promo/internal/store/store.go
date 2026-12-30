// Package store is the promo bot's state on Postgres (pgx, hand-written SQL).
// Isolation comes from the database: Open sets promo.instance on every
// connection and Row-Level Security does the rest, so nothing here filters on
// instance_id (migrations/0001_promo.sql).
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/adminstore"
	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/promo/internal/admin"
)

var (
	// ErrNotFound: not there, or another instance's (the same thing from here).
	ErrNotFound = pgstore.ErrNotFound
	// ErrConflict: something equivalent exists.
	ErrConflict = pgstore.ErrConflict
	// ErrInvalid: input refused before asking the database.
	ErrInvalid = pgstore.ErrInvalid
)

// Store is one instance's view of the database.
type Store struct {
	pgstore.SettingsTable
	pool     *pgxpool.Pool
	instance string
	admins   *adminstore.Store[admin.Perms]
	// Capped reports whether send limits and start times of campaigns apply;
	// nil: they do.
	Capped func(ctx context.Context) bool
}

func tenant(instanceID string) pgstore.Tenant {
	// A 48 MB bot does not need more connections than this.
	return pgstore.Tenant{Setting: "promo.instance", IdentityFunc: "promo_current_instance()", ID: instanceID, MaxConns: 6}
}

// Open connects as one instance and verifies the database agrees.
func Open(ctx context.Context, dsn, instanceID string) (*Store, error) {
	pool, err := pgstore.Open(ctx, dsn, tenant(instanceID))
	if err != nil {
		return nil, err
	}
	return &Store{SettingsTable: pgstore.SettingsTable{Pool: pool}, pool: pool, instance: instanceID, admins: adminstore.New(pool, adminSpec())}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Pool is the connection pool, for the pairing store of kit/link, which keeps
// its own table in the same database under the same isolation.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Instance is the id this store is bound to.
func (s *Store) Instance() string { return s.instance }

// Ping re-verifies the identity.
func (s *Store) Ping(ctx context.Context) error {
	return pgstore.Verify(ctx, s.pool, tenant(s.instance))
}

func wrap(op string, err error) error { return pgstore.Wrap(op, err) }

func isNotFound(err error) bool { return errors.Is(err, ErrNotFound) }

func (s *Store) capped(ctx context.Context) bool { return s.Capped == nil || s.Capped(ctx) }
