package marzneshin

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

var _ panel.Lister = (*Panel)(nil)

// pages reads a paginated list (?page=&size=, {"items":[…],"pages":n}).
func pages[T any](ctx context.Context, p *Panel, path string) ([]T, error) {
	out := []T{}
	for page := 1; page <= maxPages; page++ {
		var got struct {
			Items []T `json:"items"`
			Pages int `json:"pages"`
		}
		q := path + "?size=100&page=" + strconv.Itoa(page)
		if err := p.c.Do(ctx, http.MethodGet, q, nil, &got); err != nil {
			return nil, err
		}
		out = append(out, got.Items...)
		if page >= got.Pages || len(got.Items) == 0 {
			break
		}
	}
	return out, nil
}

// ListConfigs implements panel.Lister: GET /api/services.
func (p *Panel) ListConfigs(ctx context.Context) (panel.Inventory, error) {
	list, err := pages[struct {
		ID   int             `json:"id"`
		Name json.RawMessage `json:"name"`
	}](ctx, p, "/api/services")
	if err != nil {
		return panel.Inventory{}, err
	}
	inv := panel.Inventory{Multi: true}
	for _, s := range list {
		var name string
		_ = json.Unmarshal(s.Name, &name) // a service without a name is shown by its number
		if name == "" {
			name = "service " + strconv.Itoa(s.ID)
		}
		inbounds, err := p.serviceInbounds(ctx, s.ID)
		if err != nil {
			return panel.Inventory{}, err
		}
		inv.Configs = append(inv.Configs, panel.ConfigInfo{Ref: strconv.Itoa(s.ID), Title: name, Protocol: "service", Inbounds: inbounds})
	}
	return inv, nil
}

// serviceInbounds reads a service's inbounds. The same tag on several nodes is
// one inbound to a customer.
func (p *Panel) serviceInbounds(ctx context.Context, id int) ([]panel.Inbound, error) {
	list, err := pages[struct {
		Tag      string `json:"tag"`
		Protocol string `json:"protocol"`
		Config   string `json:"config"`
	}](ctx, p, "/api/services/"+strconv.Itoa(id)+"/inbounds")
	if err != nil {
		return nil, err
	}
	out := []panel.Inbound{}
	seen := map[string]bool{}
	for _, in := range list {
		if seen[in.Tag] {
			continue
		}
		seen[in.Tag] = true
		got := flatInbound(in.Config)
		got.Key, got.Name, got.Protocol = in.Tag, in.Tag, in.Protocol
		out = append(out, got)
	}
	return out, nil
}

// flatInbound reads what it can of an inbound's "config" text; its form is not
// documented, so anything unexpected is simply unknown.
func flatInbound(config string) panel.Inbound {
	var m map[string]any
	_ = json.Unmarshal([]byte(config), &m) // not JSON: nothing is known
	text := func(keys ...string) string {
		for _, k := range keys {
			switch v := m[k].(type) {
			case string:
				return v
			case []any:
				if len(v) == 1 {
					s, _ := v[0].(string)
					return s
				}
			}
		}
		return ""
	}
	port, _ := m["port"].(float64)
	if port < 0 || port > 65535 {
		port = 0
	}
	return panel.Inbound{Network: text("network"), Security: text("tls", "security"), Port: int(port), Path: text("path"),
		SNI: text("sni"), Host: text("host"), Fingerprint: text("fp", "fingerprint")}
}
