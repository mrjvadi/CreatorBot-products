// Package store is the guardian's state on Postgres (pgx, hand-written SQL).
// Isolation comes from the database: Open sets guardian.instance on every
// connection and Row-Level Security does the rest, so nothing here filters on
// instance_id (migrations/0001_guardian.sql).
package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/kit/adminstore"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/kit/pgstore"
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
	admins   *adminstore.Store[admin.Perms]
	pool     *pgxpool.Pool
	instance string
	locks    *forcejoin.Store
}

func tenant(instanceID string) pgstore.Tenant {
	// MaxConns 4: a 60 MB bot does not need more.
	return pgstore.Tenant{Setting: "guardian.instance", IdentityFunc: "guardian_current_instance()", ID: instanceID, MaxConns: 4}
}

// Open connects as one instance and verifies the database agrees.
func Open(ctx context.Context, dsn, instanceID string) (*Store, error) {
	pool, err := pgstore.Open(ctx, dsn, tenant(instanceID))
	if err != nil {
		return nil, err
	}
	locks, err := forcejoin.NewStore(pool, lockSchema)
	if err != nil {
		pool.Close()
		return nil, err
	}
	return &Store{SettingsTable: pgstore.SettingsTable{Pool: pool}, pool: pool, instance: instanceID, locks: locks,
		admins: adminstore.New(pool, adminSpec())}, nil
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

// ── admins ─────────────────────────────────────────────────────────────────

// adminSpec maps the guardian's permissions to the admins table's columns.
func adminSpec() adminstore.Spec[admin.Perms] {
	return adminstore.Spec[admin.Perms]{
		Cols: []string{"manage_targets", "manage_locks", "manage_texts", "manage_users", "manage_admins", "view_stats"},
		Ptrs: func(p *admin.Perms) []any {
			return []any{&p.ManageTargets, &p.ManageLocks, &p.ManageTexts, &p.ManageUsers, &p.ManageAdmins, &p.ViewStats}
		},
		Vals: func(p admin.Perms) []any {
			return []any{p.ManageTargets, p.ManageLocks, p.ManageTexts, p.ManageUsers, p.ManageAdmins, p.ViewStats}
		},
		Full: admin.Full(), Rules: admin.Rules(),
	}
}

// EnsureOwner makes id the owner with every permission (idempotent).
func (s *Store) EnsureOwner(ctx context.Context, id int64) error {
	return s.admins.EnsureOwner(ctx, id)
}

// Admin returns one admin or ErrNotFound.
func (s *Store) Admin(ctx context.Context, id int64) (admin.Admin, error) {
	return s.admins.Admin(ctx, id)
}

// Admins lists them, owner first.
func (s *Store) Admins(ctx context.Context) ([]admin.Admin, error) { return s.admins.List(ctx) }

// ChangeAdmin lets actor set target to perms, or remove target when perms is
// nil, under the admin rule, in one transaction on locked rows.
func (s *Store) ChangeAdmin(ctx context.Context, actorID, targetID int64, perms *admin.Perms) (admin.Admin, error) {
	return s.admins.Change(ctx, actorID, targetID, perms)
}

// ── users ──────────────────────────────────────────────────────────────────

// User is someone who has talked to the guardian.
type User struct {
	TelegramID int64
	FirstSeen  time.Time
	LastSeen   time.Time
	Verified   bool
	Banned     bool
	BanReason  string
}

const userCols = `telegram_id, first_seen, last_seen, verified_at is not null, banned_at is not null, ban_reason`

func scanUser(r pgx.Row) (User, error) {
	var u User
	err := r.Scan(&u.TelegramID, &u.FirstSeen, &u.LastSeen, &u.Verified, &u.Banned, &u.BanReason)
	return u, err
}

// TouchUser records a visit and returns the user as stored.
func (s *Store) TouchUser(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `insert into users (telegram_id) values ($1)
		on conflict (instance_id, telegram_id) do update set last_seen = now() returning `+userCols, id))
	return u, wrap("touch user", err)
}

// User looks one up.
func (s *Store) User(ctx context.Context, id int64) (User, error) {
	u, err := scanUser(s.pool.QueryRow(ctx, `select `+userCols+` from users where telegram_id = $1`, id))
	return u, wrap("user", err)
}

// SetVerified marks the robot check passed.
func (s *Store) SetVerified(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update users set verified_at = now() where telegram_id = $1`, id)
	return wrap("set verified", err)
}

// Ban blocks a user (creating the row when they never came).
func (s *Store) Ban(ctx context.Context, id, by int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if len([]rune(reason)) > 200 {
		reason = string([]rune(reason)[:200])
	}
	_, err := s.pool.Exec(ctx, `insert into users (telegram_id, banned_at, banned_by, ban_reason) values ($1, now(), $2, $3)
		on conflict (instance_id, telegram_id) do update set banned_at = now(), banned_by = $2, ban_reason = $3`, id, by, reason)
	return wrap("ban", err)
}

// Unban lifts a ban.
func (s *Store) Unban(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update users set banned_at = null, banned_by = null, ban_reason = '' where telegram_id = $1`, id)
	return wrap("unban", err)
}

// UserFilter narrows ListUsers. Query is an exact Telegram id; empty means all.
type UserFilter struct {
	ID         int64
	BannedOnly bool
	Limit      int
	Offset     int
}

// ListUsers pages users, newest activity first, and returns the total.
func (s *Store) ListUsers(ctx context.Context, f UserFilter) ([]User, int, error) {
	if f.Limit <= 0 || f.Limit > 100 {
		f.Limit = 30
	}
	where := `($1::bigint = 0 or telegram_id = $1) and (not $2 or banned_at is not null)`
	var total int
	if err := s.pool.QueryRow(ctx, `select count(*) from users where `+where, f.ID, f.BannedOnly).Scan(&total); err != nil {
		return nil, 0, wrap("count users", err)
	}
	rows, err := s.pool.Query(ctx, `select `+userCols+` from users where `+where+` order by last_seen desc limit $3 offset $4`, f.ID, f.BannedOnly, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, wrap("list users", err)
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, 0, wrap("list users", err)
		}
		out = append(out, u)
	}
	return out, total, wrap("list users", rows.Err())
}

// ── locks ──────────────────────────────────────────────────────────────────

// Lock is one forced-join channel; the model and its rules are kit/forcejoin's.
type Lock = forcejoin.Lock

// LockPatch changes some fields; nil leaves one alone.
type LockPatch = forcejoin.Patch

// lockSchema names the guardian's lock table (migrations 0001 and 0006).
var lockSchema = forcejoin.Schema{Table: "locks", Source: "link_source", Position: "position"}

// LockRepo is the lock storage the panel's routes work on.
func (s *Store) LockRepo() forcejoin.Repo { return s.locks }

// Locks lists all locks in display order.
func (s *Store) Locks(ctx context.Context) ([]Lock, error) { return s.locks.Locks(ctx) }

// AddLock adds a channel at the end.
func (s *Store) AddLock(ctx context.Context, chatID int64, title string, link joinlink.State) (Lock, error) {
	return s.locks.Add(ctx, Lock{ChatID: chatID, Title: title, URL: link.URL, Source: link.Source, Active: true})
}

// PatchLock updates a lock.
func (s *Store) PatchLock(ctx context.Context, id int64, p LockPatch) (Lock, error) {
	return s.locks.Patch(ctx, id, p)
}

// DeleteLock removes one.
func (s *Store) DeleteLock(ctx context.Context, id int64) error { return s.locks.Delete(ctx, id) }

// ── stats ──────────────────────────────────────────────────────────────────

// Counter kinds.
const (
	KindEntered = "entered"
	KindRefused = "refused"
	KindSent    = "sent"
)

// Bump counts one event on the day of at (UTC). Best effort for callers.
func (s *Store) Bump(ctx context.Context, kind, reason string, targetID int64, at time.Time) error {
	_, err := s.pool.Exec(ctx, `insert into stats_daily (day, kind, reason, target_id, n) values ($1, $2, $3, $4, 1)
		on conflict (instance_id, day, kind, reason, target_id) do update set n = stats_daily.n + 1`,
		at.UTC().Format("2006-01-02"), kind, reason, targetID)
	return wrap("bump", err)
}

// DayStat is one day of one counter.
type DayStat struct {
	Day    string // YYYY-MM-DD
	Kind   string
	Reason string
	N      int64
}

// Stats returns counters for the last days days (including today), summed
// over targets.
func (s *Store) Stats(ctx context.Context, days int, now time.Time) ([]DayStat, error) {
	from := now.UTC().AddDate(0, 0, -(days - 1)).Format("2006-01-02")
	rows, err := s.pool.Query(ctx, `select day::text, kind, reason, sum(n)::bigint from stats_daily where day >= $1::date
		group by day, kind, reason order by day, kind, reason`, from)
	if err != nil {
		return nil, wrap("stats", err)
	}
	defer rows.Close()
	var out []DayStat
	for rows.Next() {
		var d DayStat
		if err := rows.Scan(&d.Day, &d.Kind, &d.Reason, &d.N); err != nil {
			return nil, wrap("stats", err)
		}
		out = append(out, d)
	}
	return out, wrap("stats", rows.Err())
}

// UserCounts: total users, banned, seen in the last 7 days.
func (s *Store) UserCounts(ctx context.Context, now time.Time) (total, banned, active7 int, err error) {
	err = s.pool.QueryRow(ctx, `select count(*), count(banned_at), count(*) filter (where last_seen >= $1) from users`, now.AddDate(0, 0, -7)).Scan(&total, &banned, &active7)
	return total, banned, active7, wrap("user counts", err)
}
