// Package panel is the separate web panel of one ai-credit bot:
// an owner API plus the main pages (overview, settings, users, usage).
//
// Rules: the panel token is bound to exactly one instance and expires;
// a request naming another instance is refused (isolation). Settings
// are grouped the same way in the panel and the bot (tiers & quota,
// limits, texts & language), each with a sensible default. The owner
// never sees platform internals (provider keys, wholesale cost, edge
// or server names) — only their own bot's numbers.
package panel

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"sync"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/ledger"
	"github.com/mrjvadi/products/ai-credit/internal/model"
	"github.com/mrjvadi/products/ai-credit/internal/service"
)

// Panel serves one instance.
type Panel struct {
	InstanceID string
	Svc        *service.Service
	Token      string
	TokenTTL   time.Duration
	IssuedAt   time.Time
	Now        func() time.Time

	mu    sync.Mutex
	audit []string
}

func New(instanceID string, svc *service.Service, token string, ttl time.Duration) *Panel {
	return &Panel{
		InstanceID: instanceID, Svc: svc, Token: token,
		TokenTTL: ttl, IssuedAt: time.Now(), Now: time.Now,
	}
}

// Handler returns the panel routes.
func (p *Panel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", p.page)
	mux.HandleFunc("/api/overview", p.auth(p.overview))
	mux.HandleFunc("/api/settings", p.auth(p.settings))
	mux.HandleFunc("/api/usage", p.auth(p.usage))
	mux.HandleFunc("/api/reports", p.auth(p.reports))
	mux.HandleFunc("/api/grant", p.auth(p.grant))
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, "ok")
	})
	return mux
}

// auth checks the bearer token (constant-time), its expiry, and that
// the request does not try to reach another instance.
func (p *Panel) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if inst := r.URL.Query().Get("instance_id"); inst != "" && inst != p.InstanceID {
			http.Error(w, "forbidden: other instance", http.StatusForbidden)
			return
		}
		got := r.Header.Get("Authorization")
		want := "Bearer " + p.Token
		if p.Token == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if p.TokenTTL > 0 && p.Now().After(p.IssuedAt.Add(p.TokenTTL)) {
			http.Error(w, "panel token expired; sign in again", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func (p *Panel) overview(w http.ResponseWriter, _ *http.Request) {
	st, _ := p.Svc.Settings(p.InstanceID)
	stats := p.Svc.Ledger.Stats(p.InstanceID)
	writeJSON(w, map[string]any{
		"instance_id":       p.InstanceID,
		"plan":              st.Plan,
		"ads_mandatory":     st.AdsMandatory(),
		"settled_today":     stats.SettledToday,
		"refunded_today":    stats.RefundedToday,
		"cost_today_micro":  stats.CostTodayMicro,
		"open_credit":       stats.OpenCredit,
		"users_with_credit": stats.Users,
		"pool_balance":      p.Svc.Ledger.Balances(p.InstanceID, 0),
	})
}

// settings: GET returns grouped settings; PUT validates and stores,
// recording an audit line. Grouping mirrors the bot settings.
func (p *Panel) settings(w http.ResponseWriter, r *http.Request) {
	st, _ := p.Svc.Settings(p.InstanceID)
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, map[string]any{
			"tiers_and_quota": map[string]any{
				"enabled_tiers":     st.EnabledTiers,
				"monthly_allowance": st.MonthlyAllowance,
				"daily_free_quota":  st.DailyFreeQuota,
			},
			"limits": map[string]any{
				"daily_user_cap":           st.DailyUserCap,
				"daily_cost_cap_micro_usd": st.DailyCostCapMicroUSD,
			},
			"texts_and_language": map[string]any{
				"welcome_text": st.WelcomeText,
				"default_lang": st.DefaultLang,
				"premium":      st.Premium,
			},
			"plan":          st.Plan,
			"ads_mandatory": st.AdsMandatory(),
		})
	case http.MethodPut:
		var in model.Settings
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		// Plan and owner are platform-owned; the panel cannot change
		// them, and the instance is forced to this panel's instance.
		in.Plan, in.OwnerID = st.Plan, st.OwnerID
		if err := p.Svc.UpdateSettings(p.InstanceID, in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		p.mu.Lock()
		p.audit = append(p.audit, fmt.Sprintf("%s settings updated", p.Now().Format(time.RFC3339)))
		p.mu.Unlock()
		writeJSON(w, map[string]any{"ok": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (p *Panel) usage(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, p.Svc.Ledger.History(p.InstanceID, 0, 100))
}

func (p *Panel) reports(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, p.Svc.Reports(p.InstanceID))
}

// grant moves credit from the instance pool to a user (owner action).
// Idempotent by ref; fails closed when the pool is empty.
func (p *Panel) grant(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		UserID int64      `json:"user_id"`
		Tier   model.Tier `json:"tier"`
		Amount int        `json:"amount"`
		Ref    string     `json:"ref"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil ||
		in.UserID == 0 || in.Ref == "" || !in.Tier.Valid() {
		http.Error(w, "bad grant request", http.StatusBadRequest)
		return
	}
	if err := p.Svc.OwnerGrant(p.InstanceID, in.UserID, in.Tier, in.Amount, in.Ref); err != nil {
		status := http.StatusBadRequest
		if err == ledger.ErrNoCredit {
			status = http.StatusConflict
		}
		http.Error(w, err.Error(), status)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "balance": p.Svc.Ledger.Balance(p.InstanceID, in.UserID, in.Tier)})
}

// page is the minimal owner page (fa RTL by default, en with ?lang=en).
// The full product panel mounts the same API in the platform webkit.
func (p *Panel) page(w http.ResponseWriter, r *http.Request) {
	lang, dir := "fa", "rtl"
	title, sub := "پنل ربات هوش مصنوعی", "نمای کلی، تنظیمات حالت‌ها و سهمیه، مصرف و گزارش‌ها — از API همین پنل خوانده می‌شود."
	if r.URL.Query().Get("lang") == "en" {
		lang, dir = "en", "ltr"
		title, sub = "AI bot panel", "Overview, tier & quota settings, usage and reports — served by this panel's API."
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="%s" dir="%s"><meta charset="utf-8">
<title>%s</title><body style="font-family:system-ui;max-width:720px;margin:40px auto;padding:0 16px">
<h1>🤖 %s</h1><p>%s</p>
<ul>
<li><a href="/api/overview">/api/overview</a></li>
<li><a href="/api/settings">/api/settings</a></li>
<li><a href="/api/usage">/api/usage</a></li>
<li><a href="/api/reports">/api/reports</a></li>
</ul><p>instance: <code>%s</code></p></body></html>`,
		lang, dir, html.EscapeString(title), html.EscapeString(title),
		html.EscapeString(sub), html.EscapeString(p.InstanceID))
}
