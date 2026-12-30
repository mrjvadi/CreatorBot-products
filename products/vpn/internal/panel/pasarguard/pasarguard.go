// Package pasarguard drives a PasarGuard panel (https://github.com/PasarGuard/panel).
//
// It is Marzban's descendant and keeps /api/admin/token, /api/user/{name} and
// /api/system, so it shares marzfam with the Marzban driver. What differs, read
// from the panel's routers and models:
//   - an account joins GROUPS (group_ids, from Config.Inbounds as numbers), not
//     protocols; proxy_settings is optional and defaults to every protocol;
//   - disabling is its own call: PUT /api/user/{name}/disabled {"disabled": bool};
//   - expire may come back as an ISO datetime (marzfam.FlexTime reads both),
//     and is accepted as a unix number on input;
//   - status adds on_hold; permissions are checked per admin role (a 403 is
//     ErrAuth here, as in the other drivers).
package pasarguard

import (
	"context"
	"fmt"
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzfam"
)

// Panel is a PasarGuard connection.
type Panel struct {
	*marzfam.Base
	groups []int
}

var _ panel.Panel = (*Panel)(nil)

// New connects (lazily). cfg.Inbounds are the group ids an account joins when
// its request names none.
func New(cfg panel.Config) (*Panel, error) {
	groups, err := groupIDs(cfg.Inbounds)
	if err != nil {
		return nil, err
	}
	b, err := marzfam.NewBase(panel.KindPasarguard, cfg)
	if err != nil {
		return nil, err
	}
	return &Panel{Base: b, groups: groups}, nil
}

// Kind implements panel.Panel.
func (p *Panel) Kind() string { return panel.KindPasarguard }

// CreateUser implements panel.Panel.
func (p *Panel) CreateUser(ctx context.Context, req panel.CreateRequest) (*panel.User, error) {
	if err := panel.CheckUsername(req.Username); err != nil {
		return nil, fmt.Errorf("pasarguard create: %w", err)
	}
	groups, err := p.groupsOf(req)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"username": req.Username, "status": "active", "group_ids": groups,
		"data_limit": req.DataLimit, "expire": panel.UnixOrZero(req.ExpiresAt),
		"data_limit_reset_strategy": "no_reset",
	}
	if req.OnHoldDays > 0 {
		marzfam.OnHold(body, req.OnHoldDays)
	}
	return p.Request(ctx, http.MethodPost, "/api/user", body)
}

// EnableUser implements panel.Panel.
func (p *Panel) EnableUser(ctx context.Context, username string) error {
	return p.toggle(ctx, username, false)
}

// DisableUser implements panel.Panel.
func (p *Panel) DisableUser(ctx context.Context, username string) error {
	return p.toggle(ctx, username, true)
}

func (p *Panel) toggle(ctx context.Context, username string, disabled bool) error {
	_, err := p.Request(ctx, http.MethodPut, marzfam.UserPath(username)+"/disabled", map[string]any{"disabled": disabled})
	return err
}

func groupIDs(refs []string) ([]int, error) {
	out := make([]int, 0, len(refs))
	for _, s := range refs {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("pasarguard: group id %q is not a positive number: %w", s, panel.ErrRejected)
		}
		out = append(out, n)
	}
	return out, nil
}

// groupsOf is never empty: an account in no group would be sold but could not
// connect.
func (p *Panel) groupsOf(req panel.CreateRequest) ([]int, error) {
	if len(req.Inbounds) == 0 && len(p.groups) > 0 {
		return p.groups, nil
	}
	groups, err := groupIDs(req.Inbounds)
	if err == nil && len(groups) == 0 {
		err = fmt.Errorf("pasarguard: no group to join: %w", panel.ErrRejected)
	}
	return groups, err
}
