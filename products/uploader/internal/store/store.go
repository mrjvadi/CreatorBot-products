// Package store is the uploader's state, on Postgres, with pgx and hand-written
// SQL — and with one property the rest of the bot depends on without having to
// think about it: every connection belongs to exactly one instance, and the
// database refuses to show it any other instance's rows.
//
// # How the isolation works, and what this package's part in it is
//
// The schema (migrations/0001_uploader.sql) puts Row-Level Security on every
// table, keyed on a session setting called uploader.instance. This package's
// only job in that arrangement is to set it, once, on every connection the pool
// opens — see Open. Nothing else here mentions instance_id. No query filters on
// it, no insert supplies it. If one did, it would be redundant at best and a
// false sense of safety at worst, because the guarantee does not come from
// here; it comes from the database, and it holds for queries this package never
// wrote.
//
// # The one thing that must be atomic
//
// VerifyPassword. It locks the attempts row, checks the lockout, verifies, and
// records the outcome inside one transaction. Read-compare-write would let ten
// simultaneous guesses each see a counter of zero (UP-03).
package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
)

// ErrNotFound reports a row that is not there — or, just as likely, one that
// belongs to another instance, which from this connection is the same thing.
var ErrNotFound = errors.New("store: not found")

// ErrInvalid reports input the store refused before asking the database:
// the message says what was wrong, in a sentence a person can be shown.
var ErrInvalid = errors.New("invalid")

// ErrConflict reports a write the schema refused because something equivalent
// exists: a slug already used, an owner already set.
var ErrConflict = errors.New("store: conflicts with what is already stored")

// Store is one instance's view of the database.
type Store struct {
	pool     *pgxpool.Pool
	instance string

	// The lock library and its join requests (locks.go).
	locks *forcejoin.Store
	// reports keeps each lock's run; nil until NewLockReports.
	reports *forcejoin.Reports
	*forcejoin.RequestStore

	// box seals the guardian pairing key at rest when the host has an
	// encryption key (SetSecretBox). Nil or keyless: the key is stored plain
	// in the instance's own row (see guardian.go).
	box *secretbox.Box

	growth
	*broadcastFeed
	// onRefund runs inside a refund's transaction (the payment engine's record).
	onRefund func(ctx context.Context, tx pgx.Tx, id, by int64) error
}

// Open connects as one instance.
//
// The instance id is bound to every connection the pool opens, before that
// connection is handed to anyone, by set_config in AfterConnect. There is no
// way to get a connection from this pool that has not identified itself.
//
// It is session-scoped (the third argument, false) rather than transaction-
// scoped, because a pooled connection outlives any one transaction and must
// carry its identity into every statement it will ever run.
func Open(ctx context.Context, dsn, instanceID string) (*Store, error) {
	if instanceID == "" {
		// Not "default to something". An unidentified connection sees nothing
		// and can write nothing, which is the right behaviour for the
		// database and the wrong behaviour for a bot that thinks it is
		// running. Refuse to start instead.
		return nil, fmt.Errorf("store: an instance id is required; without one this connection would see no rows")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: parse dsn: %w", err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, `select set_config('uploader.instance', $1, false)`, instanceID)
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	s := &Store{pool: pool, instance: instanceID, growth: newGrowth(pool)}
	s.broadcastFeed = newFeed(pool, func(ctx context.Context, action string, id int64, detail string) {
		s.auditCtx(ctx, 0, action, itoa(id), detail)
	})
	if err := s.openLocks(); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.verifyIdentity(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// verifyIdentity reads the setting back through the pool, so a misconfigured
// role or a dropped AfterConnect fails at startup, loudly, rather than as a bot
// that silently has no codes.
func (s *Store) verifyIdentity(ctx context.Context) error {
	var got string
	if err := s.pool.QueryRow(ctx, `select uploader_current_instance()`).Scan(&got); err != nil {
		return fmt.Errorf("store: verifying instance identity: %w", err)
	}
	if got != s.instance {
		return fmt.Errorf("store: the database sees this connection as %q, not %q", got, s.instance)
	}
	return nil
}

// Close releases the pool.
func (s *Store) Close() { s.pool.Close() }

// Instance reports which instance this store is bound to.
func (s *Store) Instance() string { return s.instance }

// Pool is the connection pool, for the pairing store of kit/link, which keeps
// its own table in the same database under the same isolation.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// Ping is for health checks. It also re-verifies the identity, because the one
// failure that matters here is a connection that has somehow lost it.
func (s *Store) Ping(ctx context.Context) error { return s.verifyIdentity(ctx) }

func wrap(op string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("store: %s: %w", op, ErrNotFound)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique
			return fmt.Errorf("store: %s: %w (%s)", op, ErrConflict, pgErr.ConstraintName)
		case "23503": // foreign key — the thing referred to is not this instance's
			return fmt.Errorf("store: %s: %w (%s refers to something that does not exist here)", op, ErrNotFound, pgErr.ConstraintName)
		}
	}
	return fmt.Errorf("store: %s: %w", op, err)
}

// isForeignKeyViolation reports whether err is Postgres refusing a reference.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}

func nullTime(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t
}

func timeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// ── codes ──────────────────────────────────────────────────────────────────

// SaveCode inserts or updates a code and replaces its items.
//
// Items are replaced wholesale inside the same transaction: a code whose items
// are half old and half new is not a state anyone asked for.
func (s *Store) SaveCode(ctx context.Context, c code.Code) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "code.save", string(c.Slug), "")
		}
	}()
	if err := c.Validate(); err != nil {
		return err
	}
	if c.Slug.Reserved() {
		// Reserved for guardian tickets: only a code that already has this
		// very slug may be saved again (editing it must keep working).
		var have bool
		if err := s.pool.QueryRow(ctx, `select exists(select 1 from codes where id = $1 and slug = $2)`, string(c.ID), string(c.Slug)).Scan(&have); err != nil {
			return wrap("save code", err)
		}
		if !have {
			return fmt.Errorf("store: save code: %w: %w", code.ErrReservedSlug, ErrInvalid)
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("save code", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var folder any
	if c.Folder != "" {
		folder = c.Folder
	}
	// pgx encodes a nil slice as NULL, and the column is NOT NULL: "no chats
	// required" is an empty list, not an absence of the question.
	membership := c.Gates.RequireMembership
	if membership == nil {
		membership = []int64{}
	}
	_, err = tx.Exec(ctx, `
		insert into codes (id, slug, title, folder_id, enabled,
		                   require_membership, password_hash, max_downloads_per_user,
		                   expires_at, auto_delete_after_s, entitlement,
		                   created_by, created_at,
		                   protect_content, max_total_deliveries, sort_order)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		on conflict (instance_id, id) do update
		   set slug = excluded.slug,
		       title = excluded.title,
		       folder_id = excluded.folder_id,
		       enabled = excluded.enabled,
		       require_membership = excluded.require_membership,
		       password_hash = excluded.password_hash,
		       max_downloads_per_user = excluded.max_downloads_per_user,
		       expires_at = excluded.expires_at,
		       auto_delete_after_s = excluded.auto_delete_after_s,
		       entitlement = excluded.entitlement,
		       protect_content = excluded.protect_content,
		       max_total_deliveries = excluded.max_total_deliveries,
		       sort_order = excluded.sort_order`,
		string(c.ID), string(c.Slug), c.Title, folder, c.Enabled,
		membership, c.Gates.PasswordHash, c.Gates.MaxDownloadsPerUser,
		nullTime(c.Gates.ExpiresAt), int(c.Gates.AutoDeleteAfter/time.Second), nullable(c.Gates.Entitlement),
		c.CreatedBy, c.CreatedAt,
		c.ProtectContent, nullPositive(c.Gates.MaxTotalDeliveries), c.SortOrder)
	if err != nil {
		return wrap("save code", err)
	}

	if _, err := tx.Exec(ctx, `delete from code_items where code_id = $1`, string(c.ID)); err != nil {
		return wrap("save code items", err)
	}
	for _, it := range c.Items {
		entities, err := json.Marshal(nonNilEntities(it.CaptionEntities))
		if err != nil {
			return wrap("save code items", err)
		}
		if _, err := tx.Exec(ctx, insertItemSQL,
			append([]any{string(c.ID), it.Position}, itemArgs(it, string(entities))...)...); err != nil {
			return wrap("save code items", err)
		}
	}
	return wrap("save code", tx.Commit(ctx))
}

// itemArgs are the columns of one code_items row after code_id and position.
// A ref item has no file of its own; its NOT NULL file columns hold a marker.
func itemArgs(it code.Item, entities string) []any {
	if it.Kind == code.KindLink {
		it.FileID = "link"
		sum := sha256.Sum256([]byte(it.Link.URL))
		it.FileUniqueID = "link:" + hex.EncodeToString(sum[:8])
		it.TokenFingerprint = code.LinkPlaceholderFingerprint
	}
	if it.Kind == code.KindRef {
		it.FileID = "ref"
		it.FileUniqueID = fmt.Sprintf("ref:%d:%d", it.Ref.ChatID, it.Ref.MessageID)
		it.TokenFingerprint = code.RefPlaceholderFingerprint
	}
	return []any{string(it.Kind), it.FileID, it.FileUniqueID,
		it.TokenFingerprint, it.Caption, entities, it.CaptionAbove,
		nullable(it.Cover.FileID), nullable(it.Cover.FileUniqueID), nullable(it.Cover.TokenFingerprint),
		nullInt64(it.Storage.ChatID), nullInt64(it.Storage.MessageID),
		nullInt64(it.Ref.ChatID), nullInt64(it.Ref.MessageID),
		nullable(it.Link.URL), nullableIf(it.Link.URL != "", it.Link.Text)}
}

// insertItemSQL inserts one code_items row; its arguments are code_id,
// position, then itemArgs. One statement for every path that writes an item.
const insertItemSQL = `
	insert into code_items (code_id, position, kind, file_id, file_unique_id, token_fingerprint, caption,
	                        caption_entities, caption_above,
	                        cover_file_id, cover_unique_id, cover_token_fingerprint,
	                        storage_chat_id, storage_message_id, ref_chat_id, ref_message_id,
	                        link_url, link_text)
	values ($1, $2, $3, $4, $5, $6, $7, $8::jsonb, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`

// nullableIf is s, or NULL when the condition fails (a link's text without a link).
func nullableIf(ok bool, s string) any {
	if !ok {
		return nil
	}
	return s
}

// nullPositive stores 0 ("none") as NULL, so the column's CHECK (> 0) holds.
func nullPositive(n int) any {
	if n <= 0 {
		return nil
	}
	return n
}

func nullInt64(n int64) any {
	if n == 0 {
		return nil
	}
	return n
}

// nonNilEntities makes "no entities" the JSON array [] the column requires.
func nonNilEntities(e []code.Entity) []code.Entity {
	if e == nil {
		return []code.Entity{}
	}
	return e
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

const codeColumns = `id, slug, title, coalesce(folder_id, ''), enabled,
	require_membership, password_hash, max_downloads_per_user,
	expires_at, auto_delete_after_s, coalesce(entitlement, ''),
	created_by, created_at, updated_at,
	protect_content, coalesce(max_total_deliveries, 0), sort_order`

// scanCode reads one row of codeColumns. extra are further destinations for
// columns the caller appended after codeColumns (a listing's item count).
func scanCode(row pgx.Row, extra ...any) (code.Code, error) {
	var (
		c       code.Code
		expires *time.Time
		delete  int
	)
	dest := append([]any{&c.ID, &c.Slug, &c.Title, &c.Folder, &c.Enabled,
		&c.Gates.RequireMembership, &c.Gates.PasswordHash, &c.Gates.MaxDownloadsPerUser,
		&expires, &delete, &c.Gates.Entitlement,
		&c.CreatedBy, &c.CreatedAt, &c.UpdatedAt,
		&c.ProtectContent, &c.Gates.MaxTotalDeliveries, &c.SortOrder}, extra...)
	if err := row.Scan(dest...); err != nil {
		return code.Code{}, err
	}
	c.Gates.ExpiresAt = timeOrZero(expires)
	c.Gates.AutoDeleteAfter = time.Duration(delete) * time.Second
	if c.Gates.RequireMembership == nil {
		c.Gates.RequireMembership = []int64{}
	}
	return c, nil
}

func (s *Store) loadItems(ctx context.Context, c *code.Code) error {
	rows, err := s.pool.Query(ctx, `
		select position, kind, file_id, file_unique_id, token_fingerprint, caption,
		       caption_entities, caption_above,
		       coalesce(cover_file_id, ''), coalesce(cover_unique_id, ''), coalesce(cover_token_fingerprint, ''),
		       coalesce(storage_chat_id, 0), coalesce(storage_message_id, 0),
		       coalesce(ref_chat_id, 0), coalesce(ref_message_id, 0),
		       coalesce(link_url, ''), coalesce(link_text, '')
		  from code_items where code_id = $1 order by position`, string(c.ID))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			it       code.Item
			entities []byte
		)
		if err := rows.Scan(&it.Position, &it.Kind, &it.FileID, &it.FileUniqueID,
			&it.TokenFingerprint, &it.Caption, &entities, &it.CaptionAbove,
			&it.Cover.FileID, &it.Cover.FileUniqueID, &it.Cover.TokenFingerprint,
			&it.Storage.ChatID, &it.Storage.MessageID, &it.Ref.ChatID, &it.Ref.MessageID, &it.Link.URL, &it.Link.Text); err != nil {
			return err
		}
		if err := json.Unmarshal(entities, &it.CaptionEntities); err != nil {
			return fmt.Errorf("caption entities of %s/%d: %w", c.Slug, it.Position, err)
		}
		if len(it.CaptionEntities) == 0 {
			it.CaptionEntities = nil
		}
		c.Items = append(c.Items, it)
	}
	return rows.Err()
}

// CodeBySlug finds the code a user typed.
func (s *Store) CodeBySlug(ctx context.Context, slug code.Slug) (code.Code, error) {
	c, err := scanCode(s.pool.QueryRow(ctx,
		`select `+codeColumns+` from codes where slug = $1`, string(slug)))
	if err != nil {
		return code.Code{}, wrap("read code", err)
	}
	if err := s.loadItems(ctx, &c); err != nil {
		return code.Code{}, wrap("read code items", err)
	}
	return c, nil
}

// Code reads one by id.
func (s *Store) Code(ctx context.Context, id code.ID) (code.Code, error) {
	c, err := scanCode(s.pool.QueryRow(ctx,
		`select `+codeColumns+` from codes where id = $1`, string(id)))
	if err != nil {
		return code.Code{}, wrap("read code", err)
	}
	if err := s.loadItems(ctx, &c); err != nil {
		return code.Code{}, wrap("read code items", err)
	}
	return c, nil
}

// Codes lists this instance's codes, newest first, for the admin pages. Items
// are not loaded: a listing needs counts, not file ids.
func (s *Store) Codes(ctx context.Context, limit int) ([]code.Code, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx, `
		select `+codeColumns+`, (select count(*) from code_items i where i.code_id = codes.id)
		  from codes order by created_at desc limit $1`, limit)
	if err != nil {
		return nil, wrap("list codes", err)
	}
	defer rows.Close()
	var out []code.Code
	for rows.Next() {
		var items int
		c, err := scanCode(rows, &items)
		if err != nil {
			return nil, wrap("list codes", err)
		}
		// Placeholders so len(c.Items) is right in a listing without loading
		// file ids the page does not show.
		c.Items = make([]code.Item, items)
		out = append(out, c)
	}
	return out, wrap("list codes", rows.Err())
}

// DeleteCode removes a code and, by cascade, its items, attempts and delivery
// records.
func (s *Store) DeleteCode(ctx context.Context, id code.ID) (rerr error) {
	slug := s.slugOf(ctx, id)
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "code.delete", slug, "")
		}
	}()
	tag, err := s.pool.Exec(ctx, `delete from codes where id = $1`, string(id))
	if err != nil {
		return wrap("delete code", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("delete code", pgx.ErrNoRows)
	}
	return nil
}

// Search finds codes whose title or slug contains the text.
//
// The input is data, never a pattern. It is passed as a parameter and the LIKE
// metacharacters in it are escaped, so "%" in a search means a percent sign.
// The previous version built a regex from user input, reachable from an
// unauthenticated inline query; a hostile pattern could pin the shared
// database's CPU (UP-04). There is no regex here to be hostile with.
//
// It returns only enabled codes with no gates other than a download limit.
// Search is reachable before any gate has been passed, so a result that named
// gated content would be telling a non-member what is behind the lock.
func (s *Store) Search(ctx context.Context, text string, limit int) ([]code.Code, error) {
	switch {
	case limit <= 0:
		limit = 20
	case limit > 50:
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		select `+codeColumns+` from codes
		 where enabled and not named_links_only
		   and cardinality(require_membership) = 0
		   and password_hash is null
		   and entitlement is null
		   and (expires_at is null or expires_at > now())
		   and (id not like 'archive\_%' or exists (select 1 from settings s where s.key = '`+code.SharedArchiveSetting+`' and s.value = '1'))
		   and (title ilike '%' || $1 || '%' escape '\' or slug like '%' || $1 || '%' escape '\')
		 order by title
		 limit $2`, escapeLike(text), limit)
	if err != nil {
		return nil, wrap("search", err)
	}
	defer rows.Close()
	var out []code.Code
	for rows.Next() {
		c, err := scanCode(rows)
		if err != nil {
			return nil, wrap("search", err)
		}
		out = append(out, c)
	}
	return out, wrap("search", rows.Err())
}

// escapeLike makes user text safe to embed in a LIKE pattern: the three
// characters LIKE interprets become literal.
func escapeLike(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\', '%', '_':
			out = append(out, '\\')
		}
		out = append(out, s[i])
	}
	return string(out)
}

// ── passwords ──────────────────────────────────────────────────────────────

// PasswordOutcome is what VerifyPassword found.
type PasswordOutcome struct {
	// Verified is true only when the password was right.
	Verified bool

	// LockedUntil is set when the user may not try again yet. It is set both
	// when the call was refused for an existing lockout and when this failure
	// started one.
	LockedUntil time.Time

	// Failures is the consecutive failure count after this call.
	Failures int
}

// VerifyPassword checks a password attempt and records it, atomically.
//
// One transaction: lock this user's attempts row (creating it if needed), read
// the lockout, and only then compare. On failure the count goes up and a
// lockout may start; on success the count resets. Concurrent attempts
// serialise on the row lock, so ten guesses at once see ten different counters,
// not ten zeros.
//
// A code that does not exist and a wrong password produce the same outcome, at
// roughly the same cost: the argon2 work is done either way. Otherwise the
// timing tells a caller which codes are real.
func (s *Store) VerifyPassword(ctx context.Context, codeID code.ID, telegramID int64, attempt string, now time.Time) (PasswordOutcome, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return PasswordOutcome{}, wrap("verify password", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// The row is created on first attempt and locked on every one. The insert
	// is a no-op when it exists; the select for update is what serialises.
	if _, err := tx.Exec(ctx, `
		insert into code_attempts (code_id, telegram_id)
		values ($1, $2) on conflict do nothing`, string(codeID), telegramID); err != nil {
		if !isForeignKeyViolation(err) {
			// The database is broken, not the code missing. Saying "wrong
			// password" here would have a user retyping a correct password
			// through an outage, and getting locked out for it.
			return PasswordOutcome{}, wrap("verify password", err)
		}
		// A code that does not exist fails the foreign key. Answer exactly as
		// a wrong password would, after doing the same argon2 work against a
		// throwaway hash, so neither the message nor the timing says which
		// codes are real.
		gate.CheckPassword(decoyHash, attempt)
		return PasswordOutcome{Failures: 1}, nil
	}

	var (
		failures    int
		locked      *time.Time
		lastFailure *time.Time
	)
	if err := tx.QueryRow(ctx, `
		select failures, locked_until, last_failure_at from code_attempts
		 where code_id = $1 and telegram_id = $2 for update`,
		string(codeID), telegramID).Scan(&failures, &locked, &lastFailure); err != nil {
		return PasswordOutcome{}, wrap("verify password", err)
	}
	if locked != nil && now.Before(*locked) {
		// Refused without checking. Doing the argon2 work here would let a
		// locked-out attacker keep costing the server a hash per guess.
		return PasswordOutcome{LockedUntil: *locked, Failures: failures}, nil
	}
	// Old failures are forgiven. Without this, the escalation only ever
	// resets on success, and someone who forgot a password a month ago is
	// locked out on their first wrong guess today as if it were their fifth.
	if lastFailure != nil && now.Sub(*lastFailure) > gate.MaxLockout {
		failures = 0
	}

	var hash []byte
	if err := tx.QueryRow(ctx, `select password_hash from codes where id = $1`, string(codeID)).Scan(&hash); err != nil {
		return PasswordOutcome{}, wrap("verify password", err)
	}

	if gate.CheckPassword(hash, attempt) {
		if _, err := tx.Exec(ctx, `
			update code_attempts set failures = 0, locked_until = null, updated_at = now()
			 where code_id = $1 and telegram_id = $2`, string(codeID), telegramID); err != nil {
			return PasswordOutcome{}, wrap("verify password", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return PasswordOutcome{}, wrap("verify password", err)
		}
		return PasswordOutcome{Verified: true}, nil
	}

	failures++
	out := PasswordOutcome{Failures: failures}
	var until any
	if d := gate.Lockout(failures); d > 0 {
		out.LockedUntil = now.Add(d)
		until = out.LockedUntil
	}
	if _, err := tx.Exec(ctx, `
		update code_attempts
		   set failures = $3, locked_until = $4, last_failure_at = $5, updated_at = now()
		 where code_id = $1 and telegram_id = $2`, string(codeID), telegramID, failures, until, now); err != nil {
		return PasswordOutcome{}, wrap("verify password", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return PasswordOutcome{}, wrap("verify password", err)
	}
	return out, nil
}

// decoyHash is a real argon2id hash of nothing anyone knows, used to spend the
// same time on a guess against a code that does not exist as on one that does.
var decoyHash = func() []byte {
	h, err := gate.HashPassword("decoy-" + time.Now().String())
	if err != nil {
		panic(err)
	}
	return h
}()

// LockedUntil reports an existing lockout for the gate to consider before
// asking for a password at all.
func (s *Store) LockedUntil(ctx context.Context, codeID code.ID, telegramID int64) (time.Time, error) {
	var locked *time.Time
	err := s.pool.QueryRow(ctx, `
		select locked_until from code_attempts where code_id = $1 and telegram_id = $2`,
		string(codeID), telegramID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, wrap("read lockout", err)
	}
	return timeOrZero(locked), nil
}

// ── deliveries ─────────────────────────────────────────────────────────────

// Deliveries counts how many times a user has redeemed a code.
func (s *Store) Deliveries(ctx context.Context, codeID code.ID, telegramID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		select count(*) from deliveries where code_id = $1 and telegram_id = $2 and counted`,
		string(codeID), telegramID).Scan(&n)
	return n, wrap("count deliveries", err)
}

// RecordDelivery notes that the messages were sent, and when, so the limit
// counts it and auto-delete can find it.
func (s *Store) RecordDelivery(ctx context.Context, codeID code.ID, telegramID int64, messageIDs []int64) (int64, error) {
	// pgx encodes a nil slice as NULL and the column is NOT NULL. A delivery
	// with nothing to delete later is still a delivery — it must count toward
	// the limit — so nil becomes an empty array rather than a refused row.
	if messageIDs == nil {
		messageIDs = []int64{}
	}
	var id int64
	err := s.pool.QueryRow(ctx, `
		insert into deliveries (code_id, telegram_id, message_ids)
		values ($1, $2, $3) returning id`, string(codeID), telegramID, messageIDs).Scan(&id)
	return id, wrap("record delivery", err)
}
