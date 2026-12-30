package pasarguard

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

var _ panel.Lister = (*Panel)(nil)

// group is the part of GroupResponse we read.
type group struct {
	ID          int      `json:"id"`
	Name        string   `json:"name"`
	InboundTags []string `json:"inbound_tags"`
	Disabled    bool     `json:"is_disabled"`
}

// ListConfigs implements panel.Lister: GET /api/groups. A disabled group gives
// no configs, so it is not listed.
func (p *Panel) ListConfigs(ctx context.Context) (panel.Inventory, error) {
	var out struct {
		Groups []group `json:"groups"`
	}
	if err := p.C.Do(ctx, http.MethodGet, "/api/groups", nil, &out); err != nil {
		return panel.Inventory{}, err
	}
	known := p.coreInbounds(ctx)
	inv := panel.Inventory{Multi: true}
	for _, g := range out.Groups {
		if g.Disabled || g.ID <= 0 {
			continue
		}
		inv.Configs = append(inv.Configs, panel.ConfigInfo{Ref: strconv.Itoa(g.ID), Title: g.Name,
			Detail: strings.Join(g.InboundTags, "، "), Protocol: "group", Inbounds: inboundsOf(g.InboundTags, known)})
	}
	return inv, nil
}

// coreInbounds reads the inbounds of every core configuration, by tag. It needs
// a permission the admin may not have: without it only the tags are known.
func (p *Panel) coreInbounds(ctx context.Context) map[string]panel.Inbound {
	var out struct {
		Cores []struct {
			Config struct {
				Inbounds []json.RawMessage `json:"inbounds"`
			} `json:"config"`
		} `json:"cores"`
	}
	known := map[string]panel.Inbound{}
	if err := p.C.Do(ctx, http.MethodGet, "/api/cores", nil, &out); err != nil {
		return known
	}
	for _, core := range out.Cores {
		for _, raw := range core.Config.Inbounds {
			if in, ok := panel.XrayInbound(raw); ok {
				known[in.Key] = in
			}
		}
	}
	return known
}

func inboundsOf(tags []string, known map[string]panel.Inbound) []panel.Inbound {
	out := []panel.Inbound{}
	for _, tag := range tags {
		in := known[tag]
		in.Key, in.Name = tag, tag
		out = append(out, in)
	}
	return out
}
