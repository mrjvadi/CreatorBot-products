package web

import (
	"context"
	"math/rand/v2"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// hostStore keeps the hosts; they are ours, no panel is told about them.
type hostStore interface {
	HostCounts(ctx context.Context) (map[store.HostKey]int, error)
	ConfigHosts(ctx context.Context, configID int) ([]store.ConfigHost, error)
	SaveConfigHost(ctx context.Context, h store.ConfigHost) (int64, error)
	DeleteConfigHost(ctx context.Context, configID int, id int64) error
	OrderConfigHosts(ctx context.Context, configID int, inbound string, ids []int64) error
	ServiceHosts(ctx context.Context, serviceID int64) ([]hostline.Inbound, error)
}

type hostView struct {
	Inbound string `json:"inbound"`
	hostline.Host
}

type hostOptions struct {
	Securities    []string `json:"securities"`
	ALPNs         []string `json:"alpns"`
	Fingerprints  []string `json:"fingerprints"`
	Statuses      []string `json:"statuses"`
	Variables     []string `json:"variables"`
	InfoVariables []string `json:"info_variables"`
}

// replyHosts answers with a config's hosts and what a host may hold.
func (h *Handler) replyHosts(w http.ResponseWriter, r *http.Request, configID int) {
	list, err := h.Store.ConfigHosts(r.Context(), configID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := []hostView{}
	for _, x := range list {
		out = append(out, hostView{x.Inbound, x.Host})
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"hosts": out, "options": hostOptions{hostline.Securities(),
		hostline.ALPNs(), hostline.Fingerprints(), hostline.Statuses(), hostline.Variables(), hostline.InfoVariables()}})
}

// hostConfig is the config the path names; false when it has answered.
func (h *Handler) hostConfig(w http.ResponseWriter, r *http.Request) (store.Config, bool) {
	if !h.require(w, r, admin.Panels) {
		return store.Config{}, false
	}
	id, ok := pathID(w, r)
	if !ok {
		return store.Config{}, false
	}
	c, err := h.Store.Config(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return c, false
	}
	return c, true
}

func (h *Handler) listHosts(w http.ResponseWriter, r *http.Request) {
	if c, ok := h.hostConfig(w, r); ok {
		h.replyHosts(w, r, c.ID)
	}
}

type hostBody struct {
	Inbound string        `json:"inbound"`
	Host    hostline.Host `json:"host"`
}

// inboundOf finds the config's inbound named key.
func inboundOf(c store.Config, key string) (panel.Inbound, bool) {
	list := c.Listeners()
	at := slices.IndexFunc(list, func(in panel.Inbound) bool { return in.Key == key })
	if at < 0 {
		return panel.Inbound{}, false
	}
	return list[at], true
}

// hostMessage says what is wrong with a field of a host.
func hostMessage(field string) string {
	switch field {
	case "remark":
		return lang.M("web.hosts.name")
	case "address":
		return lang.M("web.hosts.address")
	case "port":
		return lang.M("web.hosts.port")
	case "sni":
		return lang.M("web.hosts.sni")
	case "host_header":
		return lang.M("web.hosts.host_header")
	case "path":
		return lang.M("web.hosts.path")
	}
	return msgInvalid
}

func validHost(w http.ResponseWriter, v hostline.Host) bool {
	field := hostline.Check(v)
	if field == "" {
		return true
	}
	badField(w, field, hostMessage(field))
	return false
}

// ownHostAddress answers 400 when a host's address is the bot's own, as
// ownAddress does for a panel's replacement address.
func (h *Handler) ownHostAddress(w http.ResponseWriter, v hostline.Host) bool {
	own := slices.ContainsFunc(v.Address, func(a string) bool { return linkaddr.SameHost(h.PublicURL, a) })
	if own {
		badField(w, "address", lang.M("web.panel.own_host"))
	}
	return own
}

// trimmed drops the blanks typed around values and empty entries.
func trimmed(v hostline.Host) hostline.Host {
	v.Remark, v.Path = strings.TrimSpace(v.Remark), strings.TrimSpace(v.Path)
	for _, l := range []*[]string{&v.Address, &v.SNI, &v.HostHeader} {
		out := []string{}
		for _, s := range *l {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
		*l = out
	}
	return v
}

// saveHost adds a host (POST) or replaces one (PUT).
func (h *Handler) saveHost(w http.ResponseWriter, r *http.Request) {
	var b hostBody
	c, ok := h.hostConfig(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	var id int64
	if r.Method == http.MethodPut {
		if id, ok = hostID(w, r); !ok {
			return
		}
	}
	if _, ok := inboundOf(c, b.Inbound); !ok {
		badField(w, "inbound", lang.M("web.hosts.no_inbound"))
		return
	}
	v := trimmed(b.Host).Normalized()
	if !validHost(w, v) || h.ownHostAddress(w, v) {
		return
	}
	v.ID = id
	saved, err := h.Store.SaveConfigHost(r.Context(), store.ConfigHost{ConfigID: c.ID, Inbound: b.Inbound, Host: v})
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "host.save", idTarget("config", c.ID), map[string]any{"host": saved, "enabled": v.Enabled, "display": v.Display})
	h.replyHosts(w, r, c.ID)
}

func hostID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	n, err := strconv.ParseInt(r.PathValue("host"), 10, 64)
	if err != nil || n <= 0 {
		fail(w, http.StatusBadRequest, "bad_id", lang.M("web.bad_id"))
		return 0, false
	}
	return n, true
}

func (h *Handler) deleteHost(w http.ResponseWriter, r *http.Request) {
	c, ok := h.hostConfig(w, r)
	if !ok {
		return
	}
	id, ok := hostID(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteConfigHost(r.Context(), c.ID, id); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "host.delete", idTarget("config", c.ID), map[string]any{"host": id})
	h.replyHosts(w, r, c.ID)
}

func (h *Handler) orderHosts(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Inbound string  `json:"inbound"`
		IDs     []int64 `json:"ids"`
	}
	c, ok := h.hostConfig(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	if err := h.Store.OrderConfigHosts(r.Context(), c.ID, b.Inbound, b.IDs); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "host.order", idTarget("config", c.ID), nil)
	h.replyHosts(w, r, c.ID)
}

// sampleAccount is who the preview is made for.
func sampleAccount(now time.Time) hostline.Account {
	end := now.AddDate(0, 0, 23)
	return hostline.Account{Username: "ali_1024", Status: "active", Used: 7 << 30, Total: 30 << 30, Expires: &end, Now: now}
}

// sampleAddress stands for the server's own address in a preview.
func (h *Handler) sampleAddress(ctx context.Context, panelID int) string {
	p, err := h.Store.Panel(ctx, panelID)
	if err != nil {
		return "server.example.com"
	}
	host := p.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	if p.LinkHost != "" {
		host = p.LinkHost
	}
	if host == "" {
		return "server.example.com"
	}
	return host
}

// previewHost makes the line a host would give a sample account; nothing is
// stored.
func (h *Handler) previewHost(w http.ResponseWriter, r *http.Request) {
	var b hostBody
	c, ok := h.hostConfig(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	in, ok := inboundOf(c, b.Inbound)
	if !ok {
		badField(w, "inbound", lang.M("web.hosts.no_inbound"))
		return
	}
	v := trimmed(b.Host).Normalized()
	if v.Remark == "" {
		v.Remark = "—"
	}
	if !validHost(w, v) {
		return
	}
	if v.Display {
		line := hostline.DisplayLink(v, sampleAccount(h.Now()))
		name, address, port := hostline.Describe(line)
		panelapi.Reply(w, http.StatusOK, map[string]any{"line": line, "name": name, "address": address, "port": port})
		return
	}
	base := hostline.Sample(hostline.Inbound{Protocol: in.Protocol, Network: in.Network, Security: in.Security,
		Path: in.Path, Port: in.Port}, h.sampleAddress(r.Context(), c.PanelID))
	// the choice among several addresses is shown as it happens: at random
	line := hostline.Line(base, v, sampleAccount(h.Now()), rand.IntN)
	name, address, port := hostline.Describe(line)
	panelapi.Reply(w, http.StatusOK, map[string]any{"line": line, "name": name, "address": address, "port": port})
}
