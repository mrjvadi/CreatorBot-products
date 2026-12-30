// Package marzneshin drives a Marzneshin panel (https://github.com/marzneshin/marzneshin).
//
// It is not Marzban's API with another name: admins log in at
// /api/admins/token, accounts live at /api/users, an account joins SERVICES
// (service_ids, from Config.Inbounds as numbers), expiry is an
// expire_strategy plus expire_date, and enabling is POST …/enable|disable.
package marzneshin

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzfam"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

// Panel is a Marzneshin connection.
type Panel struct {
	c        *rest.Client
	subBase  string
	services []int
	// PageSize is the list page size; 0 = 100.
	PageSize int
}

var _ panel.Panel = (*Panel)(nil)

// New connects (lazily). cfg.Inbounds are the service ids an account joins
// when its request names none.
func New(cfg panel.Config) (*Panel, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	services, err := serviceIDs(cfg.Inbounds)
	if err != nil {
		return nil, err
	}
	sub := cfg.SubBaseURL
	if sub == "" {
		sub = cfg.BaseURL
	}
	auth := rest.NewBearer(panel.KindMarzneshin, "/api/admins/token", cfg)
	return &Panel{c: rest.FromConfig(panel.KindMarzneshin, cfg, auth, false, nil), subBase: sub, services: services}, nil
}

// Kind implements panel.Panel.
func (p *Panel) Kind() string { return panel.KindMarzneshin }

// Health implements panel.Panel.
func (p *Panel) Health(ctx context.Context) error {
	return p.c.Do(ctx, http.MethodGet, "/api/system/stats/users", nil, nil)
}

type account struct {
	Username        string           `json:"username"`
	Enabled         bool             `json:"enabled"`
	Expired         bool             `json:"expired"`
	LimitReached    bool             `json:"data_limit_reached"`
	Strategy        string           `json:"expire_strategy"`
	OnlineAt        marzfam.FlexTime `json:"online_at"`
	ExpireDate      marzfam.FlexTime `json:"expire_date"`
	DataLimit       *int64           `json:"data_limit"`
	UsedTraffic     int64            `json:"used_traffic"`
	SubscriptionURL string           `json:"subscription_url"`
}

func (p *Panel) toUser(a account) *panel.User {
	u := &panel.User{Username: a.Username, UsedData: a.UsedTraffic, ExpiresAt: a.ExpireDate.Time, OnlineAt: a.OnlineAt.Time,
		SubURL: panel.Absolute(p.subBase, a.SubscriptionURL), Status: statusOf(a)}
	if a.DataLimit != nil {
		u.DataLimit = *a.DataLimit
	}
	return u
}

// statusOf is fail-closed: anything but a plainly healthy account is not active.
func statusOf(a account) panel.Status {
	switch {
	case !a.Enabled:
		return panel.StatusDisabled
	case a.Expired:
		return panel.StatusExpired
	case a.LimitReached:
		return panel.StatusLimited
	case a.Strategy == "start_on_first_use":
		return panel.StatusOnHold
	default:
		return panel.StatusActive
	}
}

func (p *Panel) request(ctx context.Context, method, path string, in any) (*panel.User, error) {
	var a account
	if err := p.c.Do(ctx, method, path, in, &a); err != nil {
		return nil, err
	}
	return p.toUser(a), nil
}

func userPath(username string) string { return "/api/users/" + url.PathEscape(username) }

// expiry is the strategy and date fields for an absolute expiry time.
func expiry(t time.Time) map[string]any {
	if t.IsZero() {
		return map[string]any{"expire_strategy": "never", "expire_date": nil}
	}
	return map[string]any{"expire_strategy": "fixed_date", "expire_date": t.UTC().Format(time.RFC3339)}
}

// CreateUser implements panel.Panel.
func (p *Panel) CreateUser(ctx context.Context, req panel.CreateRequest) (*panel.User, error) {
	if err := panel.CheckUsername(req.Username); err != nil {
		return nil, fmt.Errorf("marzneshin create: %w", err)
	}
	services, err := p.servicesOf(req)
	if err != nil {
		return nil, err
	}
	body := expiry(req.ExpiresAt)
	if req.OnHoldDays > 0 {
		body = map[string]any{"expire_strategy": "start_on_first_use", "usage_duration": int64(req.OnHoldDays) * 86400}
	}
	body["username"] = req.Username
	body["service_ids"] = services
	body["data_limit"] = req.DataLimit
	body["data_limit_reset_strategy"] = "no_reset"
	return p.request(ctx, http.MethodPost, "/api/users", body)
}

// GetUser implements panel.Panel.
func (p *Panel) GetUser(ctx context.Context, username string) (*panel.User, error) {
	return p.request(ctx, http.MethodGet, userPath(username), nil)
}

// UpdateUser implements panel.Panel.
func (p *Panel) UpdateUser(ctx context.Context, username string, req panel.UpdateRequest) (*panel.User, error) {
	body := map[string]any{}
	if req.ExpiresAt != nil {
		body = expiry(*req.ExpiresAt)
	}
	if req.DataLimit != nil {
		body["data_limit"] = *req.DataLimit
	}
	return p.request(ctx, http.MethodPut, userPath(username), body)
}

// EnableUser implements panel.Panel.
func (p *Panel) EnableUser(ctx context.Context, username string) error {
	return p.c.Do(ctx, http.MethodPost, userPath(username)+"/enable", nil, nil)
}

// DisableUser implements panel.Panel.
func (p *Panel) DisableUser(ctx context.Context, username string) error {
	return p.c.Do(ctx, http.MethodPost, userPath(username)+"/disable", nil, nil)
}

// DeleteUser implements panel.Panel.
func (p *Panel) DeleteUser(ctx context.Context, username string) error {
	return p.c.Do(ctx, http.MethodDelete, userPath(username), nil, nil)
}

// ResetUsage implements panel.Panel.
func (p *Panel) ResetUsage(ctx context.Context, username string) error {
	return p.c.Do(ctx, http.MethodPost, userPath(username)+"/reset", nil, nil)
}

// ActiveCount implements panel.Panel.
func (p *Panel) ActiveCount(ctx context.Context) (int, error) {
	var s struct {
		Active int `json:"active"`
	}
	if err := p.c.Do(ctx, http.MethodGet, "/api/system/stats/users", nil, &s); err != nil {
		return 0, err
	}
	return s.Active, nil
}

// maxPages stops a panel that never ends its list.
const maxPages = 2000

// ListUsers implements panel.Panel: /api/users?page=&size= answers
// {"items": [...], "pages": n}; pages count from 1.
func (p *Panel) ListUsers(ctx context.Context) ([]panel.User, error) {
	size := p.PageSize
	if size <= 0 {
		size = 100
	}
	out := []panel.User{}
	for page := 1; page <= maxPages; page++ {
		var reply struct {
			Items []account `json:"items"`
			Pages int       `json:"pages"`
		}
		path := "/api/users?page=" + strconv.Itoa(page) + "&size=" + strconv.Itoa(size)
		if err := p.c.Do(ctx, http.MethodGet, path, nil, &reply); err != nil {
			return nil, err
		}
		for _, a := range reply.Items {
			out = append(out, *p.toUser(a))
		}
		if len(reply.Items) < size || page >= reply.Pages {
			break
		}
	}
	return out, nil
}

// Caps implements panel.Capable: online_at, start_on_first_use and revoke_sub
// exist on Marzneshin; it lists no addresses and has no device limit.
func (p *Panel) Caps() panel.Caps {
	return panel.Caps{Online: true, LastSeen: true, OnHold: true, RevokeSub: true}
}

// RevokeSub implements panel.SubRevoker: POST /api/users/{name}/revoke_sub.
func (p *Panel) RevokeSub(ctx context.Context, username string) (*panel.User, error) {
	return p.request(ctx, http.MethodPost, userPath(username)+"/revoke_sub", nil)
}

func serviceIDs(refs []string) ([]int, error) {
	out := make([]int, 0, len(refs))
	for _, s := range refs {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("marzneshin: service id %q is not a positive number: %w", s, panel.ErrRejected)
		}
		out = append(out, n)
	}
	return out, nil
}

// servicesOf is never empty: an account without a service has no configs.
func (p *Panel) servicesOf(req panel.CreateRequest) ([]int, error) {
	if len(req.Inbounds) == 0 && len(p.services) > 0 {
		return p.services, nil
	}
	services, err := serviceIDs(req.Inbounds)
	if err == nil && len(services) == 0 {
		err = fmt.Errorf("marzneshin: no service to join: %w", panel.ErrRejected)
	}
	return services, err
}
