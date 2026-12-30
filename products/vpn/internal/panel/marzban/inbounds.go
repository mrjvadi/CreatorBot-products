package marzban

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/mrjvadi/products/vpn/internal/panel/marzfam"
)

// SetInbounds implements panel.InboundSetter: PUT /api/user/{name} with the
// proxies and inbounds. A protocol the account has keeps its settings, so its
// id and the customer's lines do not change.
func (p *Panel) SetInbounds(ctx context.Context, username string, refs []string) error {
	var have struct {
		Proxies map[string]json.RawMessage `json:"proxies"`
	}
	if err := p.C.Do(ctx, http.MethodGet, marzfam.UserPath(username), nil, &have); err != nil {
		return err
	}
	proxies, inbounds := joins(refs)
	for proto := range proxies {
		if settings, ok := have.Proxies[proto]; ok {
			proxies[proto] = settings
		}
	}
	_, err := p.Request(ctx, http.MethodPut, marzfam.UserPath(username), map[string]any{"proxies": proxies, "inbounds": inbounds})
	return err
}
