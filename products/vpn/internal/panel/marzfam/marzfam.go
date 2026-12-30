// Package marzfam holds what Marzban and Pasarguard share: both serve
// /api/user/{name} and /api/system behind a bearer token, and answer with the
// same account shape. The drivers add only what differs (the create body and
// how an account is disabled).
package marzfam

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

// Base is the shared part of a Marzban-family driver.
type Base struct {
	Kind   string
	C      *rest.Client
	SubURL string // base for relative subscription links
	// PageSize is the list page size; 0 = DefaultPageSize.
	PageSize int
}

// NewBase connects a driver of the family: form login at /api/admin/token.
func NewBase(kind string, cfg panel.Config) (*Base, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	auth := rest.NewBearer(kind, "/api/admin/token", cfg)
	sub := cfg.SubBaseURL
	if sub == "" {
		sub = cfg.BaseURL
	}
	return &Base{Kind: kind, C: rest.FromConfig(kind, cfg, auth, false, nil), SubURL: sub}, nil
}

// Account is the family's account JSON.
type Account struct {
	Username        string   `json:"username"`
	Status          string   `json:"status"`
	DataLimit       *int64   `json:"data_limit"`
	UsedTraffic     int64    `json:"used_traffic"`
	Expire          FlexTime `json:"expire"`
	OnlineAt        FlexTime `json:"online_at"`
	Links           []string `json:"links"`
	SubscriptionURL string   `json:"subscription_url"`
}

// ToUser converts an account to the common shape.
func (b *Base) ToUser(a Account) *panel.User {
	u := &panel.User{Username: a.Username, Status: panel.ParseStatus(a.Status), UsedData: a.UsedTraffic,
		ExpiresAt: a.Expire.Time, OnlineAt: a.OnlineAt.Time, SubURL: panel.Absolute(b.SubURL, a.SubscriptionURL), Links: a.Links}
	if a.DataLimit != nil {
		u.DataLimit = *a.DataLimit
	}
	return u
}

// Health proves the token works: /api/system needs an admin.
func (b *Base) Health(ctx context.Context) error {
	return b.C.Do(ctx, http.MethodGet, "/api/system", nil, nil)
}

// Request runs a call that answers with an account.
func (b *Base) Request(ctx context.Context, method, path string, in any) (*panel.User, error) {
	var a Account
	if err := b.C.Do(ctx, method, path, in, &a); err != nil {
		return nil, err
	}
	return b.ToUser(a), nil
}

// UserPath is the account's URL path.
func UserPath(username string) string { return "/api/user/" + url.PathEscape(username) }

// GetUser implements panel.Panel.
func (b *Base) GetUser(ctx context.Context, username string) (*panel.User, error) {
	return b.Request(ctx, http.MethodGet, UserPath(username), nil)
}

// UpdateUser implements panel.Panel: 0 means unlimited on both panels.
func (b *Base) UpdateUser(ctx context.Context, username string, req panel.UpdateRequest) (*panel.User, error) {
	body := map[string]any{}
	if req.DataLimit != nil {
		body["data_limit"] = *req.DataLimit
	}
	if req.ExpiresAt != nil {
		body["expire"] = panel.UnixOrZero(*req.ExpiresAt)
	}
	return b.Request(ctx, http.MethodPut, UserPath(username), body)
}

// DeleteUser implements panel.Panel.
func (b *Base) DeleteUser(ctx context.Context, username string) error {
	return b.C.Do(ctx, http.MethodDelete, UserPath(username), nil, nil)
}

// ResetUsage implements panel.Panel: POST /api/user/{name}/reset on both panels.
func (b *Base) ResetUsage(ctx context.Context, username string) error {
	return b.C.Do(ctx, http.MethodPost, UserPath(username)+"/reset", nil, nil)
}

// ActiveCount implements panel.Panel. /api/system names the count users_active
// on Marzban and active_users on PasarGuard.
func (b *Base) ActiveCount(ctx context.Context) (int, error) {
	var s struct {
		Marzban    int `json:"users_active"`
		Pasarguard int `json:"active_users"`
	}
	if err := b.C.Do(ctx, http.MethodGet, "/api/system", nil, &s); err != nil {
		return 0, err
	}
	return max(s.Marzban, s.Pasarguard), nil
}

// DefaultPageSize is how many accounts one list call asks for.
const DefaultPageSize = 100

// maxAccounts stops a panel that never ends its list from filling memory.
const maxAccounts = 200_000

// ListUsers implements panel.Panel: /api/users?offset=&limit= answers
// {"users": [...], "total": n} on Marzban and PasarGuard.
func (b *Base) ListUsers(ctx context.Context) ([]panel.User, error) {
	size := b.PageSize
	if size <= 0 {
		size = DefaultPageSize
	}
	out := []panel.User{}
	for offset := 0; offset < maxAccounts; offset += size {
		var page struct {
			Users []Account `json:"users"`
			Total int       `json:"total"`
		}
		path := "/api/users?offset=" + strconv.Itoa(offset) + "&limit=" + strconv.Itoa(size)
		if err := b.C.Do(ctx, http.MethodGet, path, nil, &page); err != nil {
			return nil, err
		}
		for _, a := range page.Users {
			out = append(out, *b.ToUser(a))
		}
		if len(page.Users) < size || len(out) >= page.Total {
			break
		}
	}
	return out, nil
}

// SetStatus changes only the status word (Marzban's way to enable or disable).
func (b *Base) SetStatus(ctx context.Context, username, status string) error {
	_, err := b.Request(ctx, http.MethodPut, UserPath(username), map[string]any{"status": status})
	return err
}

// FlexTime reads an expiry the panels write as a unix number, an ISO string
// or null; 0 and null mean "never".
type FlexTime struct{ time.Time }

// UnmarshalJSON implements json.Unmarshaler.
func (t *FlexTime) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" || s == "0" {
		t.Time = time.Time{}
		return nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		t.Time = time.Unix(n, 0)
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, s)
	if err != nil {
		parsed, err = time.Parse("2006-01-02T15:04:05", s) // a zone-less UTC stamp
	}
	if err != nil {
		return fmt.Errorf("expire %q is neither a unix time nor RFC 3339: %w", s, err)
	}
	t.Time = parsed
	return nil
}

// Caps implements panel.Capable: Marzban and PasarGuard report online_at,
// know the on_hold status and revoke subscriptions; neither lists addresses
// or limits devices (see README, "Panel power tools").
func (b *Base) Caps() panel.Caps {
	return panel.Caps{Online: true, LastSeen: true, OnHold: true, RevokeSub: true}
}

// RevokeSub implements panel.SubRevoker: POST /api/user/{name}/revoke_sub
// replaces the subscription link and answers the account.
func (b *Base) RevokeSub(ctx context.Context, username string) (*panel.User, error) {
	return b.Request(ctx, http.MethodPost, UserPath(username)+"/revoke_sub", nil)
}

// OnHold turns a create body into one that starts counting at the first
// connection: status on_hold and a duration in seconds, no fixed expiry.
func OnHold(body map[string]any, days int) {
	body["status"] = "on_hold"
	body["expire"] = 0
	body["on_hold_expire_duration"] = int64(days) * 86400
}
