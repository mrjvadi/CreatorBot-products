// Package panel is the bot owner's separate web panel: JSON API plus the
// main pages (dashboard, users, plans, grouped settings, blocklist /
// takedown, ads status). Mobile-first, fa/en with correct direction.
//
// Security: every request needs a session token bound to ONE instance_id
// with an expiry (expired = 401, fail-closed); a request naming another
// instance is 403; state-changing API calls need a CSRF header; customers
// never see internal infrastructure (servers, edge, resolver accounts).
package panel

import (
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/i18n"
	"github.com/mrjvadi/products/downloader/internal/service"
	"github.com/mrjvadi/products/downloader/internal/store"
)

// Session binds a panel token to one instance with an expiry.
type Session struct {
	InstanceID string
	ExpiresAt  time.Time
	CSRF       string
}

// Panel serves one instance's owner panel.
type Panel struct {
	Svc      *service.Service
	mu       sync.Mutex
	sessions map[string]Session // token -> session (hashed in production)
	now      func() time.Time
}

// New builds a panel. sessions maps bearer token → session; in production
// tokens come from the platform panel gate (apimanager), never from here.
func New(svc *service.Service, sessions map[string]Session) *Panel {
	if sessions == nil {
		sessions = map[string]Session{}
	}
	return &Panel{Svc: svc, sessions: sessions, now: time.Now}
}

// Handler returns the panel mux.
func (p *Panel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", p.page("dashboard"))
	mux.HandleFunc("GET /users", p.page("users"))
	mux.HandleFunc("GET /plans", p.page("plans"))
	mux.HandleFunc("GET /settings", p.page("settings"))
	mux.HandleFunc("GET /blocklist", p.page("blocklist"))
	mux.HandleFunc("GET /ads", p.page("ads"))
	mux.HandleFunc("GET /api/stats", p.apiStats)
	mux.HandleFunc("GET /api/users", p.apiUsers)
	mux.HandleFunc("GET /api/plans", p.apiPlans)
	mux.HandleFunc("POST /api/plans", p.apiSetPlan)
	mux.HandleFunc("GET /api/settings", p.apiSettings)
	mux.HandleFunc("POST /api/settings", p.apiSaveSettings)
	mux.HandleFunc("POST /api/blocklist", p.apiBlock)
	mux.HandleFunc("POST /api/users/block", p.apiBlockUser)
	mux.HandleFunc("GET /api/takedowns", p.apiTakedowns)
	return mux
}

// auth validates the session and instance binding. Fail-closed.
func (p *Panel) auth(w http.ResponseWriter, r *http.Request) (Session, bool) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if tok == "" {
		if c, err := r.Cookie("panel_token"); err == nil {
			tok = c.Value
		}
	}
	p.mu.Lock()
	sess, ok := p.sessions[tok]
	p.mu.Unlock()
	if !ok || tok == "" || p.now().After(sess.ExpiresAt) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return Session{}, false
	}
	if sess.InstanceID != p.Svc.InstanceID {
		http.Error(w, "forbidden", http.StatusForbidden)
		return Session{}, false
	}
	if q := r.URL.Query().Get("instance_id"); q != "" && q != sess.InstanceID {
		http.Error(w, "forbidden", http.StatusForbidden)
		return Session{}, false
	}
	if r.Method == http.MethodPost {
		if sess.CSRF == "" || r.Header.Get("X-Panel-CSRF") != sess.CSRF {
			http.Error(w, "csrf", http.StatusForbidden)
			return Session{}, false
		}
	}
	return sess, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func (p *Panel) apiStats(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	writeJSON(w, p.Svc.Stats())
}

func (p *Panel) apiUsers(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	type row struct {
		UserID    int64       `json:"user_id"`
		Tier      domain.Tier `json:"tier"`
		Downloads int         `json:"downloads"`
		Blocked   bool        `json:"blocked"`
	}
	var out []row
	for _, u := range p.Svc.Shared.Store.Users(p.Svc.InstanceID) {
		out = append(out, row{u.UserID,
			p.Svc.Shared.Store.TierOf(p.Svc.InstanceID, u.UserID),
			u.Downloads, u.Blocked})
	}
	writeJSON(w, out)
}

func (p *Panel) apiPlans(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	writeJSON(w, p.Svc.Shared.Store.Prices(p.Svc.InstanceID))
}

func (p *Panel) apiSetPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	var in struct {
		Tier         domain.Tier `json:"tier"`
		MonthlyMilli int64       `json:"monthly_milli_ton"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in); err != nil ||
		(in.Tier != domain.TierPro && in.Tier != domain.TierVIP) ||
		in.MonthlyMilli <= 0 || in.MonthlyMilli > 100_000 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p.Svc.Shared.Store.SetPrice(p.Svc.InstanceID, in.Tier, in.MonthlyMilli)
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) apiSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	writeJSON(w, p.settingsView())
}

// settingsView groups settings the same way in panel and bot (UX §11) and
// shows ads as status-only on a free instance (no off switch).
func (p *Panel) settingsView() map[string]any {
	s := p.Svc.Shared.Store.Settings(p.Svc.InstanceID)
	return map[string]any{
		"appearance": map[string]any{
			"welcome_text": s.WelcomeText, "caption_template": s.CaptionTpl},
		"access_ads": map[string]any{
			"force_join": s.ForceJoin, "ads_enabled": s.AdsEnabled,
			"ads_mandatory": p.Svc.Plan.AdsMandatory()},
		"limits": map[string]any{"max_file_mb": s.MaxFileMB},
	}
}

func (p *Panel) apiSaveSettings(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	var in store.Settings
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384)).Decode(&in); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if in.MaxFileMB < 1 || in.MaxFileMB > 500 || len(in.WelcomeText) > 1000 ||
		len(in.CaptionTpl) > 500 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if p.Svc.Plan.AdsMandatory() {
		in.AdsEnabled = true // free bot: owner cannot disable platform ads
		in.ForceJoin = true
	}
	p.Svc.Shared.Store.SaveSettings(p.Svc.InstanceID, in)
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) apiBlock(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	var in struct {
		Target string `json:"target"` // shortcode or owner handle
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil ||
		in.Target == "" || len(in.Target) > 64 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p.Svc.Shared.Store.BlockContent(p.Svc.InstanceID, in.Target)
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) apiBlockUser(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	var in struct {
		UserID  int64 `json:"user_id"`
		Blocked bool  `json:"blocked"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in); err != nil ||
		in.UserID == 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	p.Svc.Shared.Store.BlockUser(p.Svc.InstanceID, in.UserID, in.Blocked)
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) apiTakedowns(w http.ResponseWriter, r *http.Request) {
	if _, ok := p.auth(w, r); !ok {
		return
	}
	writeJSON(w, p.Svc.Shared.Store.Takedowns(p.Svc.InstanceID))
}

// page renders a main panel page (server-side, mobile-first, fa/en).
func (p *Panel) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := p.auth(w, r); !ok {
			return
		}
		lang := i18n.Parse(r.URL.Query().Get("lang"))
		st := p.Svc.Stats()
		titles := map[string][2]string{
			"dashboard": {"داشبورد", "Dashboard"},
			"users":     {"کاربران", "Users"},
			"plans":     {"اشتراک‌ها و قیمت‌ها", "Subscriptions & prices"},
			"settings":  {"تنظیمات", "Settings"},
			"blocklist": {"لیست مسدودی و حذف محتوا", "Blocklist & takedown"},
			"ads":       {"تبلیغات", "Ads"},
		}
		title := titles[name][0]
		if lang == i18n.EN {
			title = titles[name][1]
		}
		var body string
		switch name {
		case "dashboard":
			body = fmt.Sprintf(
				"<section class=card><h2>%s</h2><p>%d</p></section>"+
					"<section class=card><h2>%s</h2><p>%d</p></section>"+
					"<section class=card><h2>%s</h2><p>%d / %d</p></section>",
				esc(lang, "دانلودها", "Downloads"), st.Downloads,
				esc(lang, "کاربران", "Users"), st.Users,
				esc(lang, "سهمیه حل لینک امروز", "Today's resolve quota"),
				st.ResolveUsedToday, st.ResolveCapToday)
		case "ads":
			if st.AdsMandatory {
				body = "<section class=card><p>" + esc(lang,
					"تبلیغات در پلن رایگان فعال است و درآمد آن در کیف پول شما ثبت می‌شود.",
					"Ads are active on the free plan; earnings land in your wallet.") + "</p></section>"
			} else {
				body = "<section class=card><p>" + esc(lang,
					"تبلیغ‌های در انتظار تأیید شما در تلگرام نمایش داده می‌شوند.",
					"Ads awaiting your approval are shown in Telegram.") + "</p></section>"
			}
		default:
			body = "<section class=card><p>" + esc(lang,
				"داده‌های این بخش از API پنل خوانده می‌شود.",
				"This section is powered by the panel API.") + "</p></section>"
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><html lang="%s" dir="%s"><head><meta charset="utf-8">`+
			`<meta name="viewport" content="width=device-width,initial-scale=1">`+
			`<title>%s</title><style>body{font-family:system-ui;margin:0;padding:16px;`+
			`background:#0f1115;color:#e8eaed}nav{display:flex;gap:12px;flex-wrap:wrap}`+
			`a{color:#7cc4ff}.card{background:#1a1e26;border-radius:14px;padding:16px;`+
			`margin:12px 0}.card p{font-size:28px;margin:4px 0}</style></head><body>`+
			`<nav><a href="/?lang=%s">%s</a><a href="/users?lang=%s">%s</a>`+
			`<a href="/plans?lang=%s">%s</a><a href="/settings?lang=%s">%s</a>`+
			`<a href="/ads?lang=%s">%s</a></nav><h1>%s</h1>%s</body></html>`,
			lang, i18n.Dir(lang), html.EscapeString(title),
			lang, esc(lang, "داشبورد", "Dashboard"),
			lang, esc(lang, "کاربران", "Users"),
			lang, esc(lang, "اشتراک‌ها", "Plans"),
			lang, esc(lang, "تنظیمات", "Settings"),
			lang, esc(lang, "تبلیغات", "Ads"),
			html.EscapeString(title), body)
	}
}

func esc(lang i18n.Lang, fa, en string) string {
	if lang == i18n.EN {
		return html.EscapeString(en)
	}
	return html.EscapeString(fa)
}
