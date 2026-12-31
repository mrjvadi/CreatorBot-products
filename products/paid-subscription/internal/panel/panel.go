// Package panel is the per-bot web panel: JSON API + the main pages
// (dashboard, channels, plans, subscribers, orders, settings). Access is
// a short-lived bearer token bound to exactly one instance; every handler
// re-checks that binding, so a token for bot A cannot read bot B.
// Sensitive actions require an explicit confirm flag. No infrastructure
// details (servers/edge/capacity) are ever exposed here.
package panel

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"time"

	"github.com/mrjvadi/products/paid-subscription/internal/i18n"
	"github.com/mrjvadi/products/paid-subscription/internal/service"
	"github.com/mrjvadi/products/paid-subscription/internal/store"
)

type Panel struct {
	Svc        *service.Service
	Store      store.Store
	InstanceID string
	Token      string    // panel session token (from platform console proxy)
	TokenExp   time.Time // token expiry; expired = 401 (fail closed)
	Now        func() time.Time
}

func (p *Panel) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Panel) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(tok) <= len(prefix) || tok[:len(prefix)] != prefix ||
			subtle.ConstantTimeCompare([]byte(tok[len(prefix):]), []byte(p.Token)) != 1 ||
			p.now().After(p.TokenExp) {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		// Instance binding: a mismatched ?instance= is refused, never served.
		if q := r.URL.Query().Get("instance"); q != "" && q != p.InstanceID {
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

// Handler returns the panel mux.
func (p *Panel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/dashboard", p.auth(p.dashboard))
	mux.HandleFunc("GET /api/channels", p.auth(p.channels))
	mux.HandleFunc("POST /api/channels", p.auth(p.addChannel))
	mux.HandleFunc("GET /api/plans", p.auth(p.plans))
	mux.HandleFunc("POST /api/plans", p.auth(p.addPlan))
	mux.HandleFunc("GET /api/subscribers", p.auth(p.subscribers))
	mux.HandleFunc("POST /api/subscribers/{id}/extend", p.auth(p.extend))
	mux.HandleFunc("POST /api/subscribers/{id}/remove", p.auth(p.remove))
	mux.HandleFunc("GET /api/orders", p.auth(p.orders))
	mux.HandleFunc("GET /api/settings", p.auth(p.getSettings))
	mux.HandleFunc("POST /api/settings", p.auth(p.postSettings))
	mux.HandleFunc("GET /", p.auth(p.page))
	return mux
}

func (p *Panel) dashboard(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, p.Svc.Stats(p.InstanceID))
}
func (p *Panel) channels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, p.Store.Channels(p.InstanceID))
}
func (p *Panel) addChannel(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChatID    int64  `json:"chat_id"`
		Title     string `json:"title"`
		CanInvite bool   `json:"can_invite"`
		CanBan    bool   `json:"can_ban"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil || in.ChatID == 0 {
		http.Error(w, `{"error":"invalid"}`, http.StatusBadRequest)
		return
	}
	ch, err := p.Svc.AddChannel(p.InstanceID, in.ChatID, in.Title, in.CanInvite, in.CanBan)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
		return
	}
	writeJSON(w, ch)
}
func (p *Panel) plans(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, p.Store.Plans(p.InstanceID, r.URL.Query().Get("channel")))
}
func (p *Panel) addPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChannelID  string `json:"channel_id"`
		Name       string `json:"name"`
		Days       int    `json:"days"`
		PriceMinor int64  `json:"price_minor"`
		Currency   string `json:"currency"`
		Capacity   int    `json:"capacity"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		http.Error(w, `{"error":"invalid"}`, http.StatusBadRequest)
		return
	}
	plan, err := p.Svc.AddPlan(p.InstanceID, in.ChannelID, in.Name, in.Days, in.PriceMinor, in.Currency, in.Capacity)
	if err != nil {
		http.Error(w, `{"error":"`+err.Error()+`"}`, http.StatusBadRequest)
		return
	}
	writeJSON(w, plan)
}
func (p *Panel) subscribers(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 0 {
		page = 0
	}
	all := p.Store.Subs(p.InstanceID)
	out := all[:0:0]
	for _, s := range all {
		if status == "" || string(s.Status) == status {
			out = append(out, s)
		}
	}
	const size = 50
	start := page * size
	if start > len(out) {
		start = len(out)
	}
	end := start + size
	if end > len(out) {
		end = len(out)
	}
	writeJSON(w, map[string]any{"total": len(out), "page": page, "items": out[start:end]})
}
func (p *Panel) extend(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Days    int  `json:"days"`
		Confirm bool `json:"confirm"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in)
	if !in.Confirm || in.Days <= 0 {
		http.Error(w, `{"error":"confirm_required"}`, http.StatusBadRequest)
		return
	}
	inst, _ := p.Store.Instance(p.InstanceID)
	sub, err := p.Svc.ManualExtend(p.InstanceID, inst.OwnerID, r.PathValue("id"), in.Days)
	if err != nil {
		http.Error(w, `{"error":"not_found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, sub)
}
func (p *Panel) remove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Why     string `json:"why"`
		Confirm bool   `json:"confirm"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in)
	if !in.Confirm {
		http.Error(w, `{"error":"confirm_required"}`, http.StatusBadRequest)
		return
	}
	inst, _ := p.Store.Instance(p.InstanceID)
	if err := p.Svc.ManualRemove(context.Background(), p.InstanceID, inst.OwnerID, r.PathValue("id"), in.Why); err != nil {
		http.Error(w, `{"error":"not_found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}
func (p *Panel) orders(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, p.Store.Orders(p.InstanceID))
}
func (p *Panel) getSettings(w http.ResponseWriter, r *http.Request) {
	inst, err := p.Store.Instance(p.InstanceID)
	if err != nil {
		http.Error(w, `{"error":"not_found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]any{
		"grace_days": inst.GraceDays, "trial_days": inst.TrialDays,
		"show_count": inst.ShowCount, "tier": inst.Tier,
	})
}
func (p *Panel) postSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		GraceDays int  `json:"grace_days"`
		TrialDays int  `json:"trial_days"`
		ShowCount bool `json:"show_count"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&in) != nil {
		http.Error(w, `{"error":"invalid"}`, http.StatusBadRequest)
		return
	}
	inst, err := p.Svc.UpdateSettings(p.InstanceID, in.GraceDays, in.TrialDays, in.ShowCount)
	if err != nil {
		http.Error(w, `{"error":"invalid"}`, http.StatusBadRequest)
		return
	}
	writeJSON(w, map[string]any{"grace_days": inst.GraceDays, "trial_days": inst.TrialDays, "show_count": inst.ShowCount})
}

// page renders the main panel page (mobile-first, correct direction).
// The production panel mounts the platform webkit; this keeps the product
// runnable standalone.
func (p *Panel) page(w http.ResponseWriter, r *http.Request) {
	l := i18n.Parse(r.URL.Query().Get("lang"))
	st := p.Svc.Stats(p.InstanceID)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="%s" dir="%s"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s</title><body style="font-family:system-ui;max-width:720px;margin:auto;padding:16px">
<h1>%s</h1>
<nav>%s · %s · %s · %s</nav>
<ul><li>%s: %d</li><li>%s: %d</li><li>%s: %d</li><li>%s: %d</li></ul>
</body></html>`,
		l, l.Dir(), html.EscapeString(i18n.T(l, "home_title")),
		html.EscapeString(i18n.T(l, "home_title")),
		html.EscapeString(i18n.T(l, "plans")), html.EscapeString(i18n.T(l, "my_sub")),
		html.EscapeString(i18n.T(l, "settings")), html.EscapeString(i18n.T(l, "home")),
		"active", st.Active, "trial", st.Trial, "grace", st.Grace, "orders_paid", st.OrdersPaid)
}
