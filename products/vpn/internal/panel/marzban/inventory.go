package marzban

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

var _ panel.Lister = (*Panel)(nil)

// inbound is an entry of GET /api/inbounds; the port may be a number or text.
type inbound struct {
	Tag      string          `json:"tag"`
	Protocol string          `json:"protocol"`
	Network  string          `json:"network"`
	TLS      string          `json:"tls"`
	Port     json.RawMessage `json:"port"`
}

func (p *Panel) inbounds(ctx context.Context) (map[string][]inbound, error) {
	var out map[string][]inbound
	err := p.C.Do(ctx, http.MethodGet, "/api/inbounds", nil, &out)
	return out, err
}

func portOf(raw json.RawMessage) int {
	n, err := strconv.Atoi(strings.Trim(string(raw), `"`))
	if err != nil || n < 0 || n > 65535 {
		return 0
	}
	return n
}

// ListConfigs implements panel.Lister: every inbound of every protocol.
func (p *Panel) ListConfigs(ctx context.Context) (panel.Inventory, error) {
	all, err := p.inbounds(ctx)
	if err != nil {
		return panel.Inventory{}, err
	}
	inv := panel.Inventory{Multi: true}
	for _, proto := range slices.Sorted(maps.Keys(all)) {
		for _, in := range all[proto] {
			port := portOf(in.Port)
			inv.Configs = append(inv.Configs, panel.ConfigInfo{Ref: proto + "/" + in.Tag, Title: in.Tag, Protocol: proto,
				Network: in.Network, Security: in.TLS, Port: port,
				Inbounds: []panel.Inbound{{Name: in.Tag, Protocol: proto, Network: in.Network, Security: in.TLS, Port: port}}})
		}
	}
	return inv, nil
}
