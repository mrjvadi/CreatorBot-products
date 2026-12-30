package xui

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// sellable are the inbound protocols whose clients are accounts.
func sellable(protocol string) bool {
	return slices.Contains([]string{"vless", "vmess", "trojan", "shadowsocks", "hysteria", "hysteria2"}, protocol)
}

// ListConfigs implements panel.Lister: the inbounds, and whether this version
// can put one client into several of them.
func (p *Panel) ListConfigs(ctx context.Context) (panel.Inventory, error) {
	all, err := p.inboundList(ctx)
	if err != nil {
		return panel.Inventory{}, err
	}
	inv := panel.Inventory{Multi: p.multi(ctx)}
	for _, in := range all {
		if !sellable(in.Protocol) {
			continue
		}
		title := in.Remark
		if title == "" {
			title = "inbound " + strconv.Itoa(in.ID)
		}
		got := panel.Inbound{Name: title, Protocol: in.Protocol, Port: in.Port}
		panel.XrayStream(in.Stream, &got)
		inv.Configs = append(inv.Configs, panel.ConfigInfo{Ref: strconv.Itoa(in.ID), Title: title, Protocol: in.Protocol,
			Network: got.Network, Security: got.Security, Port: in.Port, Inbounds: []panel.Inbound{got}})
	}
	return inv, nil
}

// multi asks for one page of the client list, which only the versions that
// attach a client to several inbounds have. No answer counts as "no".
func (p *Panel) multi(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, subTimeout)
	defer cancel()
	_, err := p.optional(ctx, http.MethodGet, "/panel/api/clients/list/paged?page=1&pageSize=1")
	return err == nil
}
