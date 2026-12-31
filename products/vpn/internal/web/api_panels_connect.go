package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/registry"
	"github.com/mrjvadi/products/vpn/internal/panel/xui"
)

// connectBody is what «تست اتصال» sends: the form as typed (secrets only when
// typed), and optionally the saved panel whose stored secrets fill the gaps.
type connectBody struct {
	panelBody
	PanelID int `json:"panel_id"`
}

// connectReply answers in a code the form can act on and a Persian sentence.
// It carries no secret and no panel error text.
type connectReply struct {
	Code     string        `json:"code"`
	Message  string        `json:"message"`
	Inbounds []xui.Inbound `json:"inbounds"`
	// What a 3x-ui panel reports about its subscription address.
	SubState panel.SubState `json:"sub_state,omitempty"`
	SubURL   string         `json:"sub_url,omitempty"`
	// SubDomain: the address is on a domain, so customers get the link;
	// Configs: the panel hands out configs for when there is none.
	SubDomain bool `json:"sub_domain,omitempty"`
	Configs   bool `json:"configs,omitempty"`
	// CertFingerprint is the self-signed leaf seen on a first-use test of an
	// unsaved address; it is pinned when the panel is saved and first used.
	CertFingerprint string `json:"cert_fingerprint,omitempty"`
}

// connectMessage is the Persian sentence for a diagnosis code.
func connectMessage(code string) string {
	return map[string]string{
		xui.CodeOK:         lang.M("web.connect.ok"),
		xui.CodeBadAddress: lang.M("web.connect.unreachable"),
		xui.CodeTLS:        lang.M("web.connect.tls"),
		xui.CodeBadPath:    lang.M("web.connect.web_path"),
		xui.CodeAuth:       lang.M("web.connect.denied"),
		xui.CodeNoInbounds: lang.M("web.connect.no_inbounds"),
		xui.CodeUnexpected: lang.M("web.connect.unreadable"),
		xui.CodeNoExit:     lang.M("web.connect.no_exit"),
		"no_credentials":   lang.M("web.connect.need_login"),
		"bad_inbounds":     lang.M("web.panel.bad_inbounds"),
	}[code]
}

// testConnection runs one login and one inbound listing against the panel in
// the form (unsaved) or the saved one, changing nothing. Admin-only, audited,
// and it never echoes a secret.
func (h *Handler) testConnection(w http.ResponseWriter, r *http.Request) {
	var b connectBody
	if !h.require(w, r, admin.Panels) || !decode(w, r, &b) {
		return
	}
	var cfg panel.Config
	kind := b.Kind
	if b.PanelID > 0 {
		saved, err := h.Store.PanelConfig(r.Context(), b.PanelID)
		if err != nil {
			h.storeErr(w, err)
			return
		}
		cfg, kind = saved, saved.Kind
	}
	cfg.Kind = kind
	savedBase, savedInsecure := cfg.BaseURL, cfg.InsecureTLS
	overlayConnect(&cfg, b.panelBody)
	var seenFP string
	if b.PanelID <= 0 || cfg.BaseURL != savedBase || cfg.InsecureTLS != savedInsecure {
		// An unsaved address never inherits or writes the stored pin.
		cfg.CertPin = ""
		cfg.OnCertPin = func(fp string) error { seenFP = fp; return nil }
	}
	if !contains(registry.Kinds(), kind) || kind == panel.KindManual {
		badField(w, "kind", lang.M("web.panel.kind"))
		return
	}
	d := probe(r.Context(), cfg)
	h.audit(r, "panel.test", targetOfPanel(b.PanelID), map[string]any{"kind": kind, "code": d.Code, "cert_fingerprint": seenFP})
	panelapi.Reply(w, http.StatusOK, connectReply{Code: d.Code, Message: say(w, connectMessage(d.Code)), Inbounds: panelapi.List(d.Inbounds),
		SubState: d.SubState, SubURL: d.SubURL,
		SubDomain: linkaddr.DomainURL(d.SubURL), Configs: d.Configs, CertFingerprint: seenFP})
}

func targetOfPanel(id int) string {
	if id <= 0 {
		return "panel:new"
	}
	return idTarget("panel", id)
}

// overlayConnect lays what the form holds over the stored configuration.
func overlayConnect(cfg *panel.Config, b panelBody) {
	for dst, src := range map[*string]*string{&cfg.BaseURL: b.BaseURL, &cfg.Username: b.Username, &cfg.Password: b.Password,
		&cfg.Token: b.Token, &cfg.WebBasePath: b.WebBasePath} {
		if src != nil {
			*dst = *src
		}
	}
	cfg.SubBaseURL, cfg.InsecureTLS = b.SubBaseURL, b.InsecureTLS
	if b.Inbounds != nil {
		cfg.Inbounds = b.Inbounds
	}
}

// probe diagnoses cfg. 3x-ui has the full probe (path, token, inbound list);
// the other kinds get a login-and-health check sorted into the same codes.
func probe(ctx context.Context, cfg panel.Config) xui.Diagnosis {
	if !isHTTPURL(cfg.BaseURL) {
		return xui.Diagnosis{Code: xui.CodeBadAddress}
	}
	if field, _ := missingCredential(cfg.Kind, cfg); field != "" {
		return xui.Diagnosis{Code: "no_credentials"}
	}
	if cfg.Kind == panel.KindXUI {
		return xui.Probe(ctx, cfg)
	}
	p, err := registry.New(cfg)
	if err != nil {
		return xui.Diagnosis{Code: "bad_inbounds"}
	}
	switch err := p.Health(ctx); {
	case err == nil:
		return xui.Diagnosis{Code: xui.CodeOK}
	case errors.Is(err, panel.ErrOutgoing):
		return xui.Diagnosis{Code: xui.CodeNoExit}
	case errors.Is(err, panel.ErrAuth):
		return xui.Diagnosis{Code: xui.CodeAuth}
	case errors.Is(err, panel.ErrUnavailable):
		return xui.Diagnosis{Code: xui.CodeBadAddress}
	default:
		return xui.Diagnosis{Code: xui.CodeUnexpected}
	}
}
