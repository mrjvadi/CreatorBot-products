// Package hiddify drives a Hiddify Manager panel (v2 admin API,
// https://github.com/hiddify/Hiddify-Panel): <BaseURL>/api/v2/admin/….
//
// BaseURL is the admin proxy path URL (https://host/<proxy_path>), Token the
// admin's API key sent as Hiddify-API-Key. There is no login. Accounts are
// addressed by uuid, not name, so a name is resolved through the user list.
// Hiddify counts expiry in whole days from start_date and usage in GiB; a
// request's time is rounded up to the next day.
package hiddify

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

const (
	gib = 1 << 30
	// unlimitedGiB is how "no limit" is sent: Hiddify has no null limit.
	unlimitedGiB = 1_000_000
	dateLayout   = "2006-01-02"
)

// Panel is a Hiddify connection.
type Panel struct {
	c       *rest.Client
	subBase string
	now     func() time.Time
}

var (
	_ panel.Panel     = (*Panel)(nil)
	_ panel.SubSource = (*Panel)(nil)
)

// SubscriptionAddress implements panel.SubSource. The admin API carries no
// subscription link and its users' path differs from the admin's, so without a
// typed address there is none.
func (p *Panel) SubscriptionAddress(context.Context) (string, panel.SubState) {
	if p.subBase == "" {
		return "", panel.SubOff
	}
	return p.subBase, panel.SubOK
}

// New connects (lazily).
func New(cfg panel.Config) (*Panel, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if cfg.Token == "" {
		return nil, fmt.Errorf("hiddify: an API key is required: %w", panel.ErrAuth)
	}
	c := rest.FromConfig(panel.KindHiddify, cfg, rest.Header{Name: "Hiddify-API-Key", Value: cfg.Token}, false, nil)
	return &Panel{c: c, subBase: strings.TrimRight(cfg.SubBaseURL, "/"), now: time.Now}, nil
}

// Kind implements panel.Panel.
func (p *Panel) Kind() string { return panel.KindHiddify }

// Health implements panel.Panel: /me/ answers only for a valid key.
func (p *Panel) Health(ctx context.Context) error {
	return p.c.Do(ctx, http.MethodGet, "/api/v2/admin/me/", nil, nil)
}

type account struct {
	UUID         string  `json:"uuid"`
	Name         string  `json:"name"`
	Enable       bool    `json:"enable"`
	UsageLimitGB float64 `json:"usage_limit_GB"`
	CurrentGB    float64 `json:"current_usage_GB"`
	PackageDays  int     `json:"package_days"`
	StartDate    *string `json:"start_date"`
}

func (p *Panel) toUser(a account) *panel.User {
	u := &panel.User{Username: a.Name, UsedData: int64(math.Round(a.CurrentGB * gib))}
	if a.UsageLimitGB > 0 && a.UsageLimitGB < unlimitedGiB {
		u.DataLimit = int64(math.Round(a.UsageLimitGB * gib))
	}
	if a.UUID != "" && p.subBase != "" {
		u.SubURL = p.subBase + "/" + a.UUID + "/"
	}
	started := false
	if a.StartDate != nil {
		if start, err := time.Parse(dateLayout, *a.StartDate); err == nil {
			started = true
			u.ExpiresAt = start.AddDate(0, 0, a.PackageDays)
		}
	}
	u.Status = p.statusOf(a, started, u)
	return u
}

func (p *Panel) statusOf(a account, started bool, u *panel.User) panel.Status {
	switch {
	case !a.Enable:
		return panel.StatusDisabled
	case !started:
		return panel.StatusOnHold
	case !p.now().Before(u.ExpiresAt):
		return panel.StatusExpired
	case u.DataLimit > 0 && u.UsedData >= u.DataLimit:
		return panel.StatusLimited
	default:
		return panel.StatusActive
	}
}

// list returns every account (404 means "none yet" on this panel).
func (p *Panel) list(ctx context.Context) ([]account, error) {
	var all []account
	err := p.c.Do(ctx, http.MethodGet, "/api/v2/admin/user/", nil, &all)
	if err != nil && !isNotFound(err) {
		return nil, err
	}
	return all, nil
}

func isNotFound(err error) bool { return errors.Is(err, panel.ErrNotFound) }

func (p *Panel) find(ctx context.Context, name string) (account, error) {
	all, err := p.list(ctx)
	if err != nil {
		return account{}, err
	}
	for _, a := range all {
		if a.Name == name {
			return a, nil
		}
	}
	return account{}, fmt.Errorf("hiddify user %s: %w", name, panel.ErrNotFound)
}

func limitGiB(bytes int64) float64 {
	if bytes <= 0 {
		return unlimitedGiB
	}
	return float64(bytes) / gib
}

// schedule is package_days and start_date for an absolute expiry: the account
// starts today and runs until the day containing t.
func (p *Panel) schedule(t time.Time) map[string]any {
	today := p.now().UTC().Truncate(24 * time.Hour)
	days := 3650 // "never": ten years
	if !t.IsZero() {
		days = max(1, int(math.Ceil(t.Sub(today).Hours()/24)))
	}
	return map[string]any{"package_days": days, "start_date": today.Format(dateLayout)}
}

// CreateUser implements panel.Panel.
func (p *Panel) CreateUser(ctx context.Context, req panel.CreateRequest) (*panel.User, error) {
	if err := panel.CheckUsername(req.Username); err != nil {
		return nil, fmt.Errorf("hiddify create: %w", err)
	}
	if _, err := p.find(ctx, req.Username); err == nil {
		return nil, fmt.Errorf("hiddify create %s: %w", req.Username, panel.ErrExists)
	}
	body := p.schedule(req.ExpiresAt)
	body["name"], body["enable"], body["mode"] = req.Username, true, "no_reset"
	body["usage_limit_GB"] = limitGiB(req.DataLimit)
	var a account
	if err := p.c.Do(ctx, http.MethodPost, "/api/v2/admin/user/", body, &a); err != nil {
		return nil, err
	}
	return p.toUser(a), nil
}

// GetUser implements panel.Panel.
func (p *Panel) GetUser(ctx context.Context, username string) (*panel.User, error) {
	a, err := p.find(ctx, username)
	if err != nil {
		return nil, err
	}
	return p.toUser(a), nil
}

func (p *Panel) patch(ctx context.Context, username string, body map[string]any) (*panel.User, error) {
	a, err := p.find(ctx, username)
	if err != nil {
		return nil, err
	}
	var out account
	if err := p.c.Do(ctx, http.MethodPatch, "/api/v2/admin/user/"+url.PathEscape(a.UUID)+"/", body, &out); err != nil {
		return nil, err
	}
	return p.toUser(out), nil
}

// UpdateUser implements panel.Panel.
func (p *Panel) UpdateUser(ctx context.Context, username string, req panel.UpdateRequest) (*panel.User, error) {
	body := map[string]any{}
	if req.ExpiresAt != nil {
		body = p.schedule(*req.ExpiresAt)
	}
	if req.DataLimit != nil {
		body["usage_limit_GB"] = limitGiB(*req.DataLimit)
	}
	return p.patch(ctx, username, body)
}

// EnableUser implements panel.Panel.
func (p *Panel) EnableUser(ctx context.Context, username string) error {
	_, err := p.patch(ctx, username, map[string]any{"enable": true})
	return err
}

// DisableUser implements panel.Panel.
func (p *Panel) DisableUser(ctx context.Context, username string) error {
	_, err := p.patch(ctx, username, map[string]any{"enable": false})
	return err
}

// DeleteUser implements panel.Panel.
func (p *Panel) DeleteUser(ctx context.Context, username string) error {
	a, err := p.find(ctx, username)
	if err != nil {
		return err
	}
	return p.c.Do(ctx, http.MethodDelete, "/api/v2/admin/user/"+url.PathEscape(a.UUID)+"/", nil, nil)
}

// ResetUsage implements panel.Panel: Hiddify has no reset call, its usage
// counter is a field that an update may set back to zero.
func (p *Panel) ResetUsage(ctx context.Context, username string) error {
	_, err := p.patch(ctx, username, map[string]any{"current_usage_GB": 0})
	return err
}

// ActiveCount implements panel.Panel.
func (p *Panel) ActiveCount(ctx context.Context) (int, error) {
	all, err := p.list(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, a := range all {
		if a.Enable {
			n++
		}
	}
	return n, nil
}

// ListUsers implements panel.Panel.
func (p *Panel) ListUsers(ctx context.Context) ([]panel.User, error) {
	all, err := p.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]panel.User, 0, len(all))
	for _, a := range all {
		out = append(out, *p.toUser(a))
	}
	return out, nil
}
