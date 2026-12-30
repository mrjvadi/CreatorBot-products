package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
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

// ServiceBySubToken finds the live service a page token belongs to, or
// ErrNotFound. A removed service has no page.
func (s *Store) ServiceBySubToken(ctx context.Context, token string) (Service, error) {
	if !ValidToken(token) {
		return Service{}, ErrNotFound
	}
	v, err := scanService(s.pool.QueryRow(ctx, `select `+serviceCols+` from services s
		where s.sub_token = $1 and s.status <> 'removed'`, token))
	return v, wrap("service by token", err)
}

// SubToken returns the page token of a service, making one the first time.
func (s *Store) SubToken(ctx context.Context, id int64) (string, error) {
	var tok *string
	err := s.pool.QueryRow(ctx, `select sub_token from services where id = $1 and status <> 'removed'`, id).Scan(&tok)
	if err != nil {
		return "", wrap("sub token", err)
	}
	if tok != nil {
		return *tok, nil
	}
	fresh, err := NewToken()
	if err != nil {
		return "", err
	}
	// Two admins opening the same service at once: the loser keeps the winner's token.
	err = s.pool.QueryRow(ctx, `update services set sub_token = coalesce(sub_token, $2)
		where id = $1 and status <> 'removed' returning sub_token`, id, fresh).Scan(&tok)
	if err != nil {
		return "", wrap("sub token", err)
	}
	return *tok, nil
}

// RotateSubToken replaces the page token; the old one answers 404 from now on.
func (s *Store) RotateSubToken(ctx context.Context, id int64) (string, error) {
	fresh, err := NewToken()
	if err != nil {
		return "", err
	}
	tag, err := s.pool.Exec(ctx, `update services set sub_token = $2 where id = $1 and status <> 'removed'`, id, fresh)
	if err == nil && tag.RowsAffected() == 0 {
		return "", ErrNotFound
	}
	return fresh, wrap("rotate sub token", err)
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
