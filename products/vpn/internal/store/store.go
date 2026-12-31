// Package store is the VPN bot's state on Postgres (pgx, hand-written SQL).
// Isolation comes from the database: Open sets vpn.instance on every
// connection and Row-Level Security does the rest, so nothing here filters on
// instance_id (migrations/0001_vpn.sql).
//
// Secrets (panel credentials, stock configs) are sealed with kit/secretbox
// before they are written and are read back only by the methods whose doc says
// so; nothing that lists or describes a panel ever carries them.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/adminstore"
	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/pgstore"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/trackcode"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

var (
	// ErrNotFound: not there, or another instance's (the same thing from here).
	ErrNotFound = pgstore.ErrNotFound
	// ErrConflict: something equivalent exists, or the row is still referenced.
	ErrConflict = pgstore.ErrConflict
	// ErrInvalid: input refused before or by the database.
	ErrInvalid = pgstore.ErrInvalid
)

// Store is one instance's view of the database.
type Store struct {
	pool     *pgxpool.Pool
	instance string
	box      *secretbox.Box
	admins   *adminstore.Store[admin.Perms]
	payCodes trackcode.Space
	refunded func(ctx context.Context, tx pgx.Tx, payment, by int64) error

	*discount.Codes
	*referral.Program
}

func tenant(instanceID string) pgstore.Tenant {
	return pgstore.Tenant{Setting: "vpn.instance", IdentityFunc: "vpn_current_instance()", ID: instanceID, MaxConns: 8}
}

// Open connects as one instance and verifies the database agrees. box seals
// the secrets; a keyless box makes every secret write fail (secretbox.ErrNoKey).
func Open(ctx context.Context, dsn, instanceID string, box *secretbox.Box) (*Store, error) {
	pool, err := pgstore.Open(ctx, dsn, tenant(instanceID))
	if err != nil {
		return nil, err
	}
	return &Store{pool: pool, instance: instanceID, box: box, admins: adminstore.New(pool, adminSpec()),
		payCodes: trackcode.New("vpn:payment:" + instanceID),
		Codes: discount.New(discount.Config{DB: pool, Instance: tenant(instanceID).IdentityFunc, Wrap: wrap,
			Switch: switches.Discounts().SettingKey(), DefaultOn: switches.Discounts().Default}),
		Program: referral.New(referral.Config{DB: pool, Wrap: wrap, NameColumn: "tg_username"})}, nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Pool is the connection pool (for tests and for kit/link-style stores that
// keep their own table under the same isolation).
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Instance is the id this store is bound to.
func (s *Store) Instance() string { return s.instance }

// Ping re-verifies the identity.
func (s *Store) Ping(ctx context.Context) error {
	return pgstore.Verify(ctx, s.pool, tenant(s.instance))
}

// wrap maps driver errors; a foreign-key violation (a row still in use, or a
// reference to nothing) is a conflict, which the shared mapper does not know.
func wrap(op string, err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
		return fmt.Errorf("store: %s: %w (%s)", op, ErrConflict, pg.ConstraintName)
	}
	return pgstore.Wrap(op, err)
}

// inTx runs f in one transaction, committed only if f returns nil.
func (s *Store) inTx(ctx context.Context, op string, f func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap(op, err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := f(tx); err != nil {
		return wrap(op, err)
	}
	return wrap(op, tx.Commit(ctx))
}

// requireIDs fails with ErrInvalid unless every id names a row of table
// (instance-filtered by RLS), so a bad id is a clean refusal, not a
// half-written set.
func requireIDs(ctx context.Context, tx pgx.Tx, table string, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	var n int
	if err := tx.QueryRow(ctx, `select count(*) from `+table+` where id = any($1)`, ids).Scan(&n); err != nil {
		return err
	}
	if n != len(unique(ids)) {
		return fmt.Errorf("%w: unknown id in %s", ErrInvalid, table)
	}
	return nil
}

func unique(ids []int) []int {
	seen := make(map[int]bool, len(ids))
	out := ids[:0:0]
	for _, id := range ids {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// prefixed turns "a, b, c" into "p.a, p.b, p.c" for a joined select.
func prefixed(alias, cols string) string {
	parts := strings.Split(cols, ",")
	for i, c := range parts {
		parts[i] = alias + "." + strings.TrimSpace(c)
	}
	return strings.Join(parts, ", ")
}
