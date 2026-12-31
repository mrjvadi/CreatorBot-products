package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/registry"
	"github.com/mrjvadi/products/vpn/internal/plainwarn"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// panelView is what the panel may know about a panel. It has no field for an
// address with a secret path, a username, a password or a token, so none can
// leak by accident (V7); only the host is shown.
type panelView struct {
	ID              int        `json:"id"`
	Name            string     `json:"name"`
	Kind            string     `json:"kind"`
	Host            string     `json:"host"`
	Inbounds        []string   `json:"inbounds"`
	SubBaseURL      string     `json:"sub_base_url"`
	InsecureTLS     bool       `json:"insecure_tls"`
	CertPinned      bool       `json:"cert_pinned"`
	PlainHTTP       bool       `json:"plain_http"`
	Enabled         bool       `json:"enabled"`
	Health          string     `json:"health"`
	HealthError     string     `json:"health_error"`
	HealthCheckedAt *time.Time `json:"health_checked_at"`
	FailStreak      int        `json:"fail_streak"`
	// HasCredentials says a credential is stored, never what it is.
	HasCredentials bool `json:"has_credentials"`
	// LinkHost replaces LinkFrom (empty: the panel's host) in customer links.
	LinkHost string `json:"link_host"`
	LinkFrom string `json:"link_from"`
	// NoLinks: sales from this panel carry no subscription link.
	NoLinks bool       `json:"no_links"`
	Stock   *stockView `json:"stock"`
}

type stockView struct {
	Free    int `json:"free"`
	Held    int `json:"held"`
	Retired int `json:"retired"`
}

func (h *Handler) viewPanel(r *http.Request, p store.Panel) (panelView, error) {
	v := panelView{ID: p.ID, Name: p.Name, Kind: p.Kind, Host: p.Host, Inbounds: p.Inbounds, SubBaseURL: p.SubBaseURL,
		InsecureTLS: p.InsecureTLS, CertPinned: p.CertPin != "", PlainHTTP: p.PlainHTTP, Enabled: p.Enabled, Health: p.Health, HealthError: p.HealthError,
		HealthCheckedAt: p.HealthCheckedAt, FailStreak: p.FailStreak, HasCredentials: p.Kind != panel.KindManual, LinkHost: p.LinkHost, LinkFrom: p.LinkFrom,
		NoLinks: p.NoLinks && p.SubBaseURL == ""}
	if p.Kind == panel.KindManual {
		c, err := h.Store.StockCounts(r.Context(), p.ID)
		if err != nil {
			return v, err
		}
		v.Stock = &stockView{c.Free, c.Held, c.Retired}
	}
	return v, nil
}

func (h *Handler) listPanels(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Panels) {
		return
	}
	ps, err := h.Store.Panels(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]panelView, 0, len(ps))
	for _, p := range ps {
		v, err := h.viewPanel(r, p)
		if err != nil {
			h.storeErr(w, err)
			return
		}
		out = append(out, v)
	}
	// The form says where customers' links are served from, so it is clear
	// that nothing has to be typed for that.
	served := h.pageServed(r.Context())
	// page_off: the server can serve the page and only the owner's switch is off.
	pageOff := h.PageOn && h.PublicURL != "" && !served
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out, "public_url": h.PublicURL, "page_on": served, "page_off": pageOff})
}

// panelBody is the create and update body. The secrets are write-only.
type panelBody struct {
	Name     string  `json:"name"`
	Kind     string  `json:"kind"`
	BaseURL  *string `json:"base_url"`
	Username *string `json:"username"`
	Password *string `json:"password"`
	Token    *string `json:"token"`
	// WebBasePath is the panel's secret web path (3x-ui); write-only like the secrets.
	WebBasePath *string  `json:"web_base_path"`
	Inbounds    []string `json:"inbounds"`
	SubBaseURL  string   `json:"sub_base_url"`
	InsecureTLS bool     `json:"insecure_tls"`
	Enabled     bool     `json:"enabled"`
	// nil keeps what is stored.
	LinkHost *string `json:"link_host"`
	LinkFrom *string `json:"link_from"`
}

// ownAddress answers 400 when a replacement or subscription address is the
// bot's own: customers would be sent to the bot instead of to the server.
func (h *Handler) ownAddress(w http.ResponseWriter, b *panelBody) bool {
	for field, v := range map[string]string{"link_host": str(b.LinkHost), "sub_base_url": b.SubBaseURL} {
		if linkaddr.SameHost(h.PublicURL, v) {
			badField(w, field, lang.M("web.panel.own_host"))
			return true
		}
	}
	return false
}

// linkHosts validates the typed addresses and answers 400 naming the field.
func (b *panelBody) linkHosts(w http.ResponseWriter) bool {
	for field, p := range map[string]*string{"link_host": b.LinkHost, "link_from": b.LinkFrom} {
		if p == nil {
			continue
		}
		h, err := linkaddr.Host(*p)
		if err != nil {
			badField(w, field, lang.M("web.panel.bad_host"))
			return false
		}
		*p = h
	}
	return true
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// check validates a whole panel configuration the way its driver will read
// it, without any network call, and answers 400 naming the field.
func check(w http.ResponseWriter, kind string, cfg panel.Config) bool {
	if !contains(registry.Kinds(), kind) {
		badField(w, "kind", lang.M("web.panel.kind"))
		return false
	}
	if cfg.SubBaseURL != "" && !isHTTPURL(cfg.SubBaseURL) {
		badField(w, "sub_base_url", lang.M("web.panel.bad_sub_url"))
		return false
	}
	if badWebPath(cfg.WebBasePath) {
		badField(w, "web_base_path", lang.M("web.panel.bad_web_path"))
		return false
	}
	if kind == panel.KindManual {
		if cfg.BaseURL != "" || cfg.Username != "" || cfg.Password != "" || cfg.Token != "" {
			badField(w, "base_url", lang.M("web.panel.manual"))
			return false
		}
		return true
	}
	if !isHTTPURL(cfg.BaseURL) {
		badField(w, "base_url", lang.M("web.panel.bad_url"))
		return false
	}
	if field, msg := missingCredential(kind, cfg); field != "" {
		badField(w, field, msg)
		return false
	}
	if _, err := registry.New(cfg); err != nil {
		badField(w, "inbounds", lang.M("web.panel.bad_inbounds"))
		return false
	}
	return true
}

// badWebPath reports a web base path that is not just a path.
func badWebPath(wp string) bool {
	return wp != "" && (len(wp) > 200 || strings.ContainsAny(wp, " \t\r\n?#") || strings.Contains(wp, "://"))
}

// missingCredential says which credential a kind cannot work without.
func missingCredential(kind string, cfg panel.Config) (field, msg string) {
	switch kind {
	case panel.KindHiddify:
		if cfg.Token == "" {
			return "token", lang.M("web.panel.hiddify_key")
		}
	case panel.KindXUI:
		if cfg.Token == "" && (cfg.Username == "" || cfg.Password == "") {
			return "username", lang.M("web.panel.token_or_login")
		}
	default: // the Marzban family also accepts a ready token
		if cfg.Token == "" && (cfg.Username == "" || cfg.Password == "") {
			return "username", lang.M("web.panel.login")
		}
	}
	return "", ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func isHTTPURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func checkName(w http.ResponseWriter, name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 {
		badField(w, "name", lang.M("web.panel.name"))
		return "", false
	}
	return name, true
}

func (h *Handler) createPanel(w http.ResponseWriter, r *http.Request) {
	var b panelBody
	if !h.require(w, r, admin.Panels) || !decode(w, r, &b) {
		return
	}
	name, ok := checkName(w, b.Name)
	if !ok {
		return
	}
	cfg := panel.Config{Kind: b.Kind, BaseURL: str(b.BaseURL), Username: str(b.Username), Password: str(b.Password),
		Token: str(b.Token), WebBasePath: str(b.WebBasePath), Inbounds: b.Inbounds, SubBaseURL: b.SubBaseURL,
		InsecureTLS: b.InsecureTLS}
	if !check(w, b.Kind, cfg) || !b.linkHosts(w) || h.ownAddress(w, &b) {
		return
	}
	p, err := h.Store.CreatePanel(r.Context(), store.PanelInput{Name: name, Kind: b.Kind, Inbounds: b.Inbounds,
		Secrets: store.Secrets{BaseURL: cfg.BaseURL, Username: cfg.Username, Password: cfg.Password, Token: cfg.Token,
			WebBasePath: cfg.WebBasePath},
		SubBaseURL: b.SubBaseURL, InsecureTLS: b.InsecureTLS, Enabled: b.Enabled,
		LinkHost: str(b.LinkHost), LinkFrom: str(b.LinkFrom)})
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "panel.create", idTarget("panel", p.ID), map[string]any{"name": p.Name, "kind": p.Kind, "insecure_tls": b.InsecureTLS, "plain_http": plainwarn.Plain(cfg.BaseURL)})
	h.warnPlain(r.Context(), p.ID, p.Name, cfg.BaseURL)
	if b.InsecureTLS {
		h.warnInsecure(r.Context(), p.ID, p.Name, cfg.BaseURL)
	}
	// So its configs are there to assign at once; the health check retries.
	if p.Kind != panel.KindManual && h.readConfigs(r.Context(), p) {
		if fresh, err := h.Store.Panel(r.Context(), p.ID); err == nil {
			p = fresh
		}
	}
	h.replyPanel(w, r, http.StatusCreated, p)
}

func (h *Handler) replyPanel(w http.ResponseWriter, r *http.Request, code int, p store.Panel) {
	v, err := h.viewPanel(r, p)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, code, map[string]any{"panel": v})
}

func (h *Handler) updatePanel(w http.ResponseWriter, r *http.Request) {
	var b panelBody
	if !h.require(w, r, admin.Panels) {
		return
	}
	id, ok := pathID(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	cur, err := h.Store.Panel(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	name, ok := checkName(w, b.Name)
	if !ok {
		return
	}
	patch := store.PanelPatch{Name: name, SubBaseURL: b.SubBaseURL, InsecureTLS: b.InsecureTLS,
		Enabled: b.Enabled, BaseURL: b.BaseURL, Username: b.Username, Password: b.Password, Token: b.Token, WebBasePath: b.WebBasePath,
		LinkHost: b.LinkHost, LinkFrom: b.LinkFrom}
	// Validate what the stored panel WILL be: its current credentials with the
	// patch laid over them.
	cfg, err := h.Store.PanelConfig(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	overlay(&cfg, patch)
	if !check(w, cur.Kind, cfg) || !b.linkHosts(w) || h.ownAddress(w, &b) {
		return
	}
	p, err := h.Store.UpdatePanel(r.Context(), id, patch)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "panel.update", idTarget("panel", id), map[string]any{"name": p.Name, "enabled": p.Enabled, "credentials_changed": patch.HasSecrets(), "insecure_tls": b.InsecureTLS, "plain_http": plainwarn.Plain(cfg.BaseURL)})
	if str(b.BaseURL) != "" {
		h.warnPlain(r.Context(), p.ID, p.Name, str(b.BaseURL))
	}
	if b.InsecureTLS && !cur.InsecureTLS {
		h.warnInsecure(r.Context(), p.ID, p.Name, cfg.BaseURL)
	}
	h.replyPanel(w, r, http.StatusOK, p)
}

// overlay lays a patch over a stored configuration, for validation only.
func overlay(cfg *panel.Config, p store.PanelPatch) {
	cfg.SubBaseURL, cfg.InsecureTLS = p.SubBaseURL, p.InsecureTLS
	for dst, src := range map[*string]*string{&cfg.BaseURL: p.BaseURL, &cfg.Username: p.Username, &cfg.Password: p.Password,
		&cfg.Token: p.Token, &cfg.WebBasePath: p.WebBasePath} {
		if src != nil {
			*dst = *src
		}
	}
}

func (h *Handler) deletePanel(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Panels) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeletePanel(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "panel.delete", idTarget("panel", id), nil)
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// importStock takes pasted configs, one per line.
func (h *Handler) importStock(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Text string `json:"text"`
	}
	if !h.require(w, r, admin.Panels) {
		return
	}
	id, ok := pathID(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	lines := strings.Split(strings.ReplaceAll(b.Text, "\r\n", "\n"), "\n")
	res, err := h.Store.ImportStock(r.Context(), id, lines)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "stock.import", idTarget("panel", id), map[string]any{"added": res.Added, "duplicates": res.Duplicates})
	counts, err := h.Store.StockCounts(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"added": res.Added, "duplicates": res.Duplicates, "skipped": res.Skipped,
		"stock": stockView{counts.Free, counts.Held, counts.Retired}})
}
