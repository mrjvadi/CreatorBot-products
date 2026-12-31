// Package panel is the web-panel slice of the anonymous inbox, mounted
// inside the host product's panel (channel-post / shop-support) next to its
// other sections. It exposes the dashboard, grouped settings, reports and
// blocks — and deliberately NOT message texts or sender identities
// (design §8). The single exception is an audited report snapshot.
//
// Auth is fail-closed: with no Auth func, or when Auth rejects, every route
// is 403. The instance id always comes from the authenticated session,
// never from the request, so one customer cannot address another's inbox.
package panel

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/anonymous-chat/inbox"
)

// Session is what the host panel's auth resolves for one request.
type Session struct {
	InstanceID inbox.InstanceID
	OwnerID    int64
	Lang       string
}

// Handler serves the inbox panel routes.
type Handler struct {
	Service *inbox.Service
	// Auth resolves the host panel session. Required; nil fails closed.
	Auth func(r *http.Request) (Session, bool)
	// Audit is called before a report snapshot is revealed (kit/auditlog in
	// production). Required for the snapshot route; nil fails closed there.
	Audit func(sess Session, action, target string)
}

// Routes registers the panel slice on the host mux. Prefix is the host's
// choice, e.g. "/inbox".
func (h *Handler) Routes(mux *http.ServeMux, prefix string) {
	prefix = strings.TrimSuffix(prefix, "/")
	mux.HandleFunc("GET "+prefix, h.page)
	mux.HandleFunc("GET "+prefix+"/api/stats", h.stats)
	mux.HandleFunc("GET "+prefix+"/api/settings", h.getSettings)
	mux.HandleFunc("POST "+prefix+"/api/settings", h.postSettings)
	mux.HandleFunc("POST "+prefix+"/api/link/rotate", h.rotateLink)
	mux.HandleFunc("GET "+prefix+"/api/threads", h.threads)
	mux.HandleFunc("GET "+prefix+"/api/reports", h.reports)
	mux.HandleFunc("POST "+prefix+"/api/reports/{id}/decide", h.decideReport)
	mux.HandleFunc("GET "+prefix+"/api/reports/{id}/snapshot", h.snapshot)
	mux.HandleFunc("GET "+prefix+"/api/blocks", h.blocks)
	mux.HandleFunc("POST "+prefix+"/api/blocks/{code}/unblock", h.unblock)
	mux.HandleFunc("POST "+prefix+"/api/upgrade", h.upgrade)
}

func (h *Handler) session(w http.ResponseWriter, r *http.Request) (Session, bool) {
	if h.Auth == nil {
		http.Error(w, "forbidden", http.StatusForbidden)
		return Session{}, false
	}
	sess, ok := h.Auth(r)
	if !ok || sess.InstanceID == "" || sess.OwnerID == 0 {
		http.Error(w, "forbidden", http.StatusForbidden)
		return Session{}, false
	}
	sess.Lang = inbox.NormalizeLang(sess.Lang)
	if q := r.URL.Query().Get("lang"); q == "fa" || q == "en" {
		sess.Lang = q
	}
	return sess, true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	switch err {
	case inbox.ErrForbidden:
		status = http.StatusForbidden
	case inbox.ErrNotFound:
		status = http.StatusNotFound
	case inbox.ErrQuota, inbox.ErrRateLimited:
		status = http.StatusTooManyRequests
	}
	// Error text is a stable code, never internal detail or user data.
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func (h *Handler) stats(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	stats, err := h.Service.Stats(sess.InstanceID, sess.OwnerID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// settingsView is the grouped settings model shared by bot and panel
// (UX standard §11): general, texts, conversation, filters, plan.
type settingsView struct {
	General struct {
		Enabled       bool      `json:"enabled"`
		LinkExpiresAt time.Time `json:"link_expires_at,omitempty"`
	} `json:"general"`
	Texts struct {
		Welcome   map[string]string `json:"welcome"`
		AutoReply map[string]string `json:"auto_reply"`
	} `json:"texts"`
	Conversation struct {
		AllowFollowUp bool `json:"allow_follow_up"`
	} `json:"conversation"`
	Filters struct {
		BlockedWords []string `json:"blocked_words"`
	} `json:"filters"`
	Plan struct {
		Plan           inbox.Plan `json:"plan"`
		MonthlyQuota   int        `json:"monthly_quota"`
		UsedThisPeriod int        `json:"used_this_period"`
		AdsEnabled     bool       `json:"ads_enabled"`
	} `json:"plan"`
}

func viewOf(st *inbox.Settings) settingsView {
	var v settingsView
	v.General.Enabled = st.Enabled
	v.General.LinkExpiresAt = st.LinkExpiresAt
	v.Texts.Welcome = st.Welcome
	v.Texts.AutoReply = st.AutoReply
	v.Conversation.AllowFollowUp = st.AllowFollowUp
	v.Filters.BlockedWords = st.BlockedWords
	v.Plan.Plan = st.Plan
	v.Plan.MonthlyQuota = st.MonthlyQuota
	v.Plan.UsedThisPeriod = st.UsedThisPeriod
	v.Plan.AdsEnabled = st.AdsEnabled()
	return v
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	st, err := h.Service.OwnerSettings(sess.InstanceID, sess.OwnerID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, viewOf(st))
}

// postSettings accepts a partial grouped update. Plan/quota are NOT
// editable here: they change only through the host subscription flow.
type settingsPatch struct {
	Enabled       *bool             `json:"enabled"`
	Welcome       map[string]string `json:"welcome"`
	AutoReply     map[string]string `json:"auto_reply"`
	AllowFollowUp *bool             `json:"allow_follow_up"`
	BlockedWords  []string          `json:"blocked_words"`
}

func (h *Handler) postSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	var p settingsPatch
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return
	}
	st, err := h.Service.Configure(sess.InstanceID, sess.OwnerID, func(s *inbox.Settings) {
		if p.Enabled != nil {
			s.Enabled = *p.Enabled
		}
		if p.Welcome != nil {
			s.Welcome = capTexts(p.Welcome)
		}
		if p.AutoReply != nil {
			s.AutoReply = capTexts(p.AutoReply)
		}
		if p.AllowFollowUp != nil {
			s.AllowFollowUp = *p.AllowFollowUp
		}
		if p.BlockedWords != nil {
			s.BlockedWords = capWords(p.BlockedWords)
		}
	})
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, viewOf(st))
}

func capTexts(m map[string]string) map[string]string {
	out := map[string]string{}
	for _, lang := range []string{"fa", "en"} {
		if v := strings.TrimSpace(m[lang]); v != "" {
			if len([]rune(v)) > 500 {
				v = string([]rune(v)[:500])
			}
			out[lang] = v
		}
	}
	return out
}

func capWords(words []string) []string {
	out := []string{}
	for _, w := range words {
		w = strings.TrimSpace(w)
		if w != "" && len([]rune(w)) <= 64 && len(out) < 200 {
			out = append(out, w)
		}
	}
	return out
}

func (h *Handler) rotateLink(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	token, expires, err := h.Service.RotateLink(sess.InstanceID, sess.OwnerID, 0)
	if err != nil {
		fail(w, err)
		return
	}
	// The token is returned once to the authenticated owner; the host UI
	// renders t.me/<bot>?start=ask_<token>. It is never logged here.
	writeJSON(w, http.StatusOK, map[string]any{
		"start_payload": inbox.StartPayload(token),
		"expires_at":    expires,
	})
}

func (h *Handler) threads(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	page := 0
	fmt.Sscanf(r.URL.Query().Get("page"), "%d", &page)
	views, total, err := h.Service.ListForOwner(sess.InstanceID, sess.OwnerID, page, 8)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"threads": views, "total": total, "page": page})
}

func (h *Handler) reports(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	out, err := h.Service.ListReports(sess.InstanceID, sess.OwnerID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reports": out})
}

func (h *Handler) decideReport(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	var body struct {
		Decision string `json:"decision"` // dismiss | warn | ban
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return
	}
	if err := h.Service.DecideReport(r.Context(), sess.InstanceID, sess.OwnerID, r.PathValue("id"), body.Decision); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) snapshot(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	if h.Audit == nil {
		// No audit trail, no snapshot reveal (fail-closed, design §8).
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	h.Audit(sess, "anon.report.snapshot.view", r.PathValue("id"))
	msgs, err := h.Service.ReportSnapshot(sess.InstanceID, sess.OwnerID, r.PathValue("id"))
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (h *Handler) blocks(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	out, err := h.Service.ListBlocks(sess.InstanceID, sess.OwnerID)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"blocks": out})
}

func (h *Handler) unblock(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	if err := h.Service.Unblock(sess.InstanceID, sess.OwnerID, r.PathValue("code")); err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) upgrade(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	var body struct {
		Months int `json:"months"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	_ = json.NewDecoder(r.Body).Decode(&body)
	ref, err := h.Service.RequestUpgrade(r.Context(), sess.InstanceID, sess.OwnerID, body.Months)
	if err != nil {
		fail(w, err)
		return
	}
	// Checkout itself is the host subscription flow (kit/payments → botpay).
	writeJSON(w, http.StatusOK, map[string]string{"checkout_ref": ref})
}

// --- dashboard page ---------------------------------------------------------

var pageTmpl = template.Must(template.New("inbox").Parse(`<!doctype html>
<html lang="{{.Lang}}" dir="{{.Dir}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>body{font-family:system-ui,sans-serif;margin:0;padding:16px;max-width:720px;margin-inline:auto}
.card{border:1px solid #8884;border-radius:12px;padding:16px;margin:12px 0}
h1{font-size:20px}h2{font-size:16px;margin:0 0 8px}.muted{opacity:.7}
a{color:inherit}.row{display:flex;gap:12px;flex-wrap:wrap}.stat{font-size:22px;font-weight:700}</style>
</head><body>
<p><a href="?lang=fa">🇮🇷 فارسی</a> · <a href="?lang=en">🇬🇧 English</a></p>
<h1>{{.Title}}</h1>
<div class="card"><h2>{{.Dashboard}}</h2>
<div class="row">
<div><div class="stat">{{.Stats.ReceivedPeriod}}</div><div class="muted">{{.Received}}</div></div>
<div><div class="stat">{{.Stats.OpenThreads}}</div><div class="muted">{{.OpenThreads}}</div></div>
<div><div class="stat">{{.Stats.Blocked}}</div><div class="muted">{{.Blocked}}</div></div>
<div><div class="stat">{{.Stats.OpenReports}}</div><div class="muted">{{.Reports}}</div></div>
</div>
<p class="muted">{{.PlanLine}}</p></div>
<div class="card"><h2>{{.Settings}}</h2><p class="muted">{{.SettingsHint}}</p></div>
<div class="card"><h2>{{.Reports}}</h2><p class="muted">{{.ReportsHint}}</p></div>
<div class="card"><h2>{{.Blocks}}</h2><p class="muted">{{.BlocksHint}}</p></div>
<p class="muted">{{.PrivacyNote}}</p>
</body></html>`))

func (h *Handler) page(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	stats, err := h.Service.Stats(sess.InstanceID, sess.OwnerID)
	if err != nil {
		fail(w, err)
		return
	}
	labels := map[string]map[string]string{
		"fa": {"dashboard": "داشبورد صندوق", "received": "پیام این دوره", "open": "گفت‌وگوی باز",
			"blocked": "بلاک‌شده", "reports": "گزارش باز", "settings": "تنظیمات",
			"settingsHint": "عمومی · متن‌ها · گفت‌وگو · فیلترها · پلن — از API تنظیمات یا همین صفحه در پنل میزبان.",
			"reportsHint":  "گزارش‌ها بدون هویت فرستنده؛ تصمیم: نادیده، هشدار یا بن.",
			"blocksHint":   "فقط کد گفت‌وگو و زمان؛ هویت بلاک‌شده نمایش داده نمی‌شود.",
			"privacy":      "متن پیام‌ها و هویت فرستنده در پنل نیست؛ پاسخ از داخل ربات داده می‌شود.",
			"planFree":     "پلن رایگان — تبلیغ فقط بیرون گفت‌وگو نمایش داده می‌شود.",
			"planPaid":     "پلن پولی — بدون تبلیغ."},
		"en": {"dashboard": "Inbox dashboard", "received": "Messages this period", "open": "Open conversations",
			"blocked": "Blocked", "reports": "Open reports", "settings": "Settings",
			"settingsHint": "General · Texts · Conversation · Filters · Plan — via the settings API or this page in the host panel.",
			"reportsHint":  "Reports carry no sender identity; decide: dismiss, warn or ban.",
			"blocksHint":   "Thread code and time only; blocked identities are never shown.",
			"privacy":      "Message texts and sender identities are not in the panel; replies happen inside the bot.",
			"planFree":     "Free plan — ads appear only outside conversations.",
			"planPaid":     "Paid plan — no ads."},
	}
	l := labels[sess.Lang]
	planLine := l["planPaid"]
	if stats.Plan != inbox.PlanPaid {
		planLine = l["planFree"]
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = pageTmpl.Execute(w, map[string]any{
		"Lang": sess.Lang, "Dir": inbox.Dir(sess.Lang),
		"Title": inbox.T(sess.Lang, "inbox.title"), "Stats": stats,
		"Dashboard": l["dashboard"], "Received": l["received"], "OpenThreads": l["open"],
		"Blocked": l["blocked"], "Reports": l["reports"], "Settings": l["settings"],
		"SettingsHint": l["settingsHint"], "ReportsHint": l["reportsHint"],
		"BlocksHint": l["blocksHint"], "PrivacyNote": l["privacy"], "PlanLine": planLine,
	})
}
