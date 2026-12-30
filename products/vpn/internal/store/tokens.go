package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// MaxTokens bounds the tokens that are alive at once.
const MaxTokens = 50

// APIToken is a token as it is listed: never its secret or hash.
type APIToken struct {
	ID         int64
	Name       string
	Prefix     string
	Perms      []string
	ReadOnly   bool
	CreatedBy  int64
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
}

// NewAPIToken is what creating one needs.
type NewAPIToken struct {
	Name, Prefix string
	Hash         []byte
	Perms        []string
	ReadOnly     bool
	CreatedBy    int64
	ExpiresAt    *time.Time
}

//nolint:gosec // column names of api_tokens, not a credential
const tokenCols = `id, name, prefix, perms, read_only, created_by, created_at, expires_at, last_used_at`

func scanToken(r pgx.Row) (APIToken, error) {
	var t APIToken
	err := r.Scan(&t.ID, &t.Name, &t.Prefix, &t.Perms, &t.ReadOnly, &t.CreatedBy, &t.CreatedAt, &t.ExpiresAt, &t.LastUsedAt)
	return t, err
}

// CreateAPIToken stores one; ErrConflict when MaxTokens are already alive.
func (s *Store) CreateAPIToken(ctx context.Context, in NewAPIToken) (APIToken, error) {
	var out APIToken
	err := s.inTx(ctx, "create api token", func(tx pgx.Tx) error {
		// One instance creates one at a time, so the count holds.
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended($1, 0))`, "vpn-token:"+s.instance); err != nil {
			return err
		}
		var alive int
		if err := tx.QueryRow(ctx, `select count(*) from api_tokens where revoked_at is null`).Scan(&alive); err != nil {
			return err
		}
		if alive >= MaxTokens {
			return ErrConflict
		}
		var err error
		out, err = scanToken(tx.QueryRow(ctx, `insert into api_tokens (name, prefix, hash, perms, read_only, created_by, expires_at)
			values ($1,$2,$3,$4,$5,$6,$7) returning `+tokenCols,
			in.Name, in.Prefix, in.Hash, nonNil(in.Perms), in.ReadOnly, in.CreatedBy, in.ExpiresAt))
		return err
	})
	return out, err
}

// APITokens lists the tokens that were not revoked, newest first.
func (s *Store) APITokens(ctx context.Context) ([]APIToken, error) {
	rows, err := s.pool.Query(ctx, `select `+tokenCols+` from api_tokens where revoked_at is null order by id desc`)
	if err != nil {
		return nil, wrap("api tokens", err)
	}
	defer rows.Close()
	out := []APIToken{}
	for rows.Next() {
		t, err := scanToken(rows)
		if err != nil {
			return nil, wrap("api tokens", err)
		}
		out = append(out, t)
	}
	return out, wrap("api tokens", rows.Err())
}

// RevokeAPIToken stops a token for good.
func (s *Store) RevokeAPIToken(ctx context.Context, id int64, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `update api_tokens set revoked_at = $2 where id = $1 and revoked_at is null`, id, now)
	if err != nil {
		return wrap("revoke api token", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("revoke api token", pgx.ErrNoRows)
	}
	return nil
}

// UseAPIToken finds the live token of a hash and notes its use (to the
// minute); ErrNotFound for an unknown, revoked or expired one.
func (s *Store) UseAPIToken(ctx context.Context, hash []byte, now time.Time) (APIToken, error) {
	t, err := scanToken(s.pool.QueryRow(ctx, `update api_tokens
		set last_used_at = case when last_used_at is null or last_used_at < $2::timestamptz - interval '1 minute' then $2 else last_used_at end
		where hash = $1 and revoked_at is null and (expires_at is null or expires_at > $2)
		returning `+tokenCols, hash, now))
	return t, wrap("use api token", err)
}
