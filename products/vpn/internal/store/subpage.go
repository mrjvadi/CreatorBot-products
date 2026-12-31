package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// TokenLen is the length of a subscription page token: 24 random bytes in
// unpadded URL-safe base64 (192 bits; the column's CHECK says the same).
const TokenLen = 32

// NewToken makes a fresh page token.
func NewToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", wrap("new token", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ValidToken reports whether t has the shape of a token, so a request that
// cannot be one never reaches the database.
func ValidToken(t string) bool {
	if len(t) != TokenLen {
		return false
	}
	for _, c := range t {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// tokenHash is what lookup uses; the token itself is never stored in clear
// (LAW-BOT-VPN-08). 192 random bits need no KDF.
func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Store) tokenAAD(id int64) string {
	return s.aad("subtoken:" + strconv.FormatInt(id, 10))
}

func (s *Store) sealToken(id int64, token string) ([]byte, error) {
	return s.box.Seal(token, s.tokenAAD(id))
}

// ServiceBySubToken finds the live service a page token belongs to, or
// ErrNotFound. A removed service has no page. Lookup is by hash; a legacy
// plaintext row not yet backfilled is matched once and migrated.
func (s *Store) ServiceBySubToken(ctx context.Context, token string) (Service, error) {
	if !ValidToken(token) {
		return Service{}, ErrNotFound
	}
	v, err := scanService(s.pool.QueryRow(ctx, `select `+serviceCols+` from services s
		where s.sub_token_hash = $1 and s.status <> 'removed'`, tokenHash(token)))
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return v, wrap("service by token", err)
	}
	// Legacy row: plaintext present, hash backfill not done yet.
	v, err = scanService(s.pool.QueryRow(ctx, `select `+serviceCols+` from services s
		where s.sub_token = $1 and s.status <> 'removed'`, token))
	if err != nil {
		return v, wrap("service by token", err)
	}
	_ = s.migrateSubToken(ctx, v.ID, token)
	return v, nil
}

// migrateSubToken seals and hashes one legacy plaintext token and nulls the
// plaintext. Idempotent.
func (s *Store) migrateSubToken(ctx context.Context, id int64, token string) error {
	sealed, err := s.sealToken(id, token)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `update services
		set sub_token_hash = $2, sub_token_sealed = $3, sub_token = null
		where id = $1 and sub_token = $4`, id, tokenHash(token), sealed, token)
	return wrap("migrate sub token", err)
}

// MigrateSubTokens backfills every legacy plaintext token at start, so no
// plaintext remains in the database. Returns how many rows were migrated.
func (s *Store) MigrateSubTokens(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, `select id, sub_token from services where sub_token is not null`)
	if err != nil {
		return 0, wrap("migrate sub tokens", err)
	}
	type row struct {
		id    int64
		token string
	}
	var legacy []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.token); err != nil {
			rows.Close()
			return 0, wrap("migrate sub tokens", err)
		}
		legacy = append(legacy, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, wrap("migrate sub tokens", err)
	}
	for _, r := range legacy {
		if err := s.migrateSubToken(ctx, r.id, r.token); err != nil {
			return 0, err
		}
	}
	return len(legacy), nil
}

// SubToken returns the page token of a service, making one the first time.
// The stored copy is sealed; without the instance key it cannot be shown,
// but the customer's link keeps working by hash.
func (s *Store) SubToken(ctx context.Context, id int64) (string, error) {
	var sealed []byte
	var legacy *string
	err := s.pool.QueryRow(ctx, `select sub_token_sealed, sub_token from services
		where id = $1 and status <> 'removed'`, id).Scan(&sealed, &legacy)
	if err != nil {
		return "", wrap("sub token", err)
	}
	if legacy != nil {
		if err := s.migrateSubToken(ctx, id, *legacy); err != nil {
			return "", err
		}
		return *legacy, nil
	}
	if sealed != nil {
		tok, err := s.box.Open(sealed, s.tokenAAD(id))
		return tok, wrap("sub token", err)
	}
	fresh, err := NewToken()
	if err != nil {
		return "", err
	}
	sealedFresh, err := s.sealToken(id, fresh)
	if err != nil {
		return "", err
	}
	// Two admins opening the same service at once: the loser keeps the winner's.
	err = s.pool.QueryRow(ctx, `update services
		set sub_token_hash = coalesce(sub_token_hash, $2),
		    sub_token_sealed = coalesce(sub_token_sealed, $3)
		where id = $1 and status <> 'removed' returning sub_token_sealed`,
		id, tokenHash(fresh), sealedFresh).Scan(&sealed)
	if err != nil {
		return "", wrap("sub token", err)
	}
	tok, err := s.box.Open(sealed, s.tokenAAD(id))
	return tok, wrap("sub token", err)
}

// writeSubToken atomically replaces hash and sealed copy and nulls any
// legacy plaintext: rotation and revocation share it.
func (s *Store) writeSubToken(ctx context.Context, id int64, token string) error {
	sealed, err := s.sealToken(id, token)
	if err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `update services
		set sub_token_hash = $2, sub_token_sealed = $3, sub_token = null
		where id = $1 and status <> 'removed'`, id, tokenHash(token), sealed)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("write sub token", err)
}

// RotateSubToken replaces the page token; the old one answers 404 from now on.
func (s *Store) RotateSubToken(ctx context.Context, id int64) (string, error) {
	fresh, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := s.writeSubToken(ctx, id, fresh); err != nil {
		return "", err
	}
	return fresh, nil
}

// Looks of the page.
const (
	LookLight  = "light"
	LookGlass  = "glass"
	LookNight  = "night"
	LookCustom = "custom"
)

// SubPage is how the instance's subscription page looks. Logo is the stored,
// already re-encoded PNG; it is not part of the JSON the panel reads.
type SubPage struct {
	Brand      string
	Look       string
	Accent     string
	Background string
	Foreground string
	SupportURL string
	Logo       []byte
	UpdatedAt  time.Time
}

// SubPage reads the page settings; an instance that never saved any gets the defaults.
func (s *Store) SubPage(ctx context.Context) (SubPage, error) {
	p := SubPage{Look: LookLight}
	err := s.pool.QueryRow(ctx, `select brand, look, accent, background, foreground, support_url, logo, updated_at
		from sub_page`).Scan(&p.Brand, &p.Look, &p.Accent, &p.Background, &p.Foreground, &p.SupportURL, &p.Logo, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return SubPage{Look: LookLight}, nil
	}
	return p, wrap("sub page", err)
}

// SaveSubPage stores the page settings; keepLogo true leaves the stored logo
// alone, otherwise p.Logo (nil = none) replaces it.
func (s *Store) SaveSubPage(ctx context.Context, p SubPage, keepLogo bool) error {
	_, err := s.pool.Exec(ctx, `insert into sub_page (brand, look, accent, background, foreground, support_url, logo)
		values ($1, $2, $3, $4, $5, $6, $7)
		on conflict (instance_id) do update set brand = $1, look = $2, accent = $3, background = $4,
			foreground = $5, support_url = $6, logo = case when $8 then sub_page.logo else $7 end, updated_at = now()`,
		p.Brand, p.Look, p.Accent, p.Background, p.Foreground, p.SupportURL, p.Logo, keepLogo)
	return wrap("save sub page", err)
}
