// Package marzban drives a Marzban panel (https://github.com/Gozargah/Marzban):
// POST /api/admin/token, /api/user, /api/system.
package marzban

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzfam"
)

// Panel is a Marzban connection. A config reference is "protocol/inbound tag",
// or a bare protocol name for every inbound of it. Default: vless.
type Panel struct {
	*marzfam.Base
	protocols []string
}

var _ panel.Panel = (*Panel)(nil)

// New connects (lazily; nothing is sent until the first call).
func New(cfg panel.Config) (*Panel, error) {
	b, err := marzfam.NewBase(panel.KindMarzban, cfg)
	if err != nil {
		return nil, err
	}
	protos := cfg.Inbounds
	if len(protos) == 0 {
		protos = []string{"vless"}
	}
	return &Panel{Base: b, protocols: protos}, nil
}

// Kind implements panel.Panel.
func (p *Panel) Kind() string { return panel.KindMarzban }

// CreateUser implements panel.Panel.
func (p *Panel) CreateUser(ctx context.Context, req panel.CreateRequest) (*panel.User, error) {
	if err := panel.CheckUsername(req.Username); err != nil {
		return nil, fmt.Errorf("marzban create: %w", err)
	}
	proxies, inbounds := joins(panel.TargetsOf(req, p.protocols))
	body := map[string]any{
		"username": req.Username, "proxies": proxies, "status": "active",
		"data_limit": req.DataLimit, "expire": panel.UnixOrZero(req.ExpiresAt),
		"data_limit_reset_strategy": "no_reset",
	}
	if len(inbounds) > 0 {
		body["inbounds"] = inbounds
	}
	if req.OnHoldDays > 0 {
		marzfam.OnHold(body, req.OnHoldDays)
	}
	return p.Request(ctx, http.MethodPost, "/api/user", body)
}

// EnableUser implements panel.Panel.
func (p *Panel) EnableUser(ctx context.Context, username string) error {
	return p.SetStatus(ctx, username, "active")
}

// DisableUser implements panel.Panel.
func (p *Panel) DisableUser(ctx context.Context, username string) error {
	return p.SetStatus(ctx, username, "disabled")
}

// joins turns config references into the account's proxies and, for protocols
// named inbound by inbound, its inbounds. A protocol named bare joins all of
// them (no list).
func joins(refs []string) (map[string]any, map[string][]string) {
	proxies, inbounds, all := map[string]any{}, map[string][]string{}, map[string]bool{}
	for _, ref := range refs {
		proto, tag, tagged := strings.Cut(ref, "/")
		proxies[proto] = map[string]any{}
		if tagged {
			inbounds[proto] = append(inbounds[proto], tag)
		} else {
			all[proto] = true
		}
	}
	for proto := range all {
		delete(inbounds, proto)
	}
	return proxies, inbounds
}
