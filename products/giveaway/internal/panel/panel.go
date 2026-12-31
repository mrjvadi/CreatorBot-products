// Package panel پنل وب جدا برای هر ربات است: API JSON + صفحه‌های اصلی
// (داشبورد، کمپین‌ها، جزئیات و شرکت‌کننده‌ها، صف تقلب، تنظیمات، بسته ممیزی).
// در استقرار فرانت React روی همین API سوار می‌شود و گیت kit/panelapi جلو آن است؛
// اینجا احراز هویت توکنی با انقضا و جداسازی instance اعمال می‌شود (fail-closed).
package panel

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/draw"
	"github.com/mrjvadi/products/giveaway/internal/service"
	"github.com/mrjvadi/products/giveaway/internal/store"
)

// Session نشست پنل؛ توکن منقضی یعنی دسترسی قطع (fail-closed).
type Session struct {
	InstanceID string
	UserID     int64
	ExpiresAt  time.Time
}

// Panel هندلر HTTP پنل یک استقرار چندمشتری؛ instance از نشست می‌آید، نه از URL.
type Panel struct {
	Svc      *service.Service
	Store    store.Store
	Sessions map[string]Session // توکن -> نشست (در استقرار از گیت پلتفرم)
	Now      func() time.Time
}

func (p *Panel) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Handler مسیرها را ثبت می‌کند.
func (p *Panel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", p.pageDashboard)
	mux.HandleFunc("GET /campaigns", p.pageCampaigns)
	mux.HandleFunc("GET /settings", p.pageSettings)
	mux.HandleFunc("GET /api/dashboard", p.apiDashboard)
	mux.HandleFunc("GET /api/campaigns", p.apiListCampaigns)
	mux.HandleFunc("POST /api/campaigns", p.apiCreateCampaign)
	mux.HandleFunc("POST /api/campaigns/{id}/publish", p.apiPublish)
	mux.HandleFunc("POST /api/campaigns/{id}/close", p.apiClose)
	mux.HandleFunc("POST /api/campaigns/{id}/cancel", p.apiCancel)
	mux.HandleFunc("GET /api/campaigns/{id}", p.apiCampaignDetail)
	mux.HandleFunc("GET /api/campaigns/{id}/participants", p.apiParticipants)
	mux.HandleFunc("GET /api/campaigns/{id}/participants.csv", p.apiParticipantsCSV)
	mux.HandleFunc("GET /api/campaigns/{id}/audit-bundle", p.apiAuditBundle)
	mux.HandleFunc("GET /api/campaigns/{id}/flags", p.apiFlags)
	mux.HandleFunc("POST /api/campaigns/{id}/disqualify", p.apiDisqualify)
	mux.HandleFunc("POST /api/campaigns/{id}/deliver", p.apiDeliver)
	mux.HandleFunc("GET /api/settings", p.apiSettings)
	mux.HandleFunc("PUT /api/settings", p.apiUpdateSettings)
	return mux
}

func (p *Panel) auth(w http.ResponseWriter, r *http.Request) (Session, bool) {
	tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	viaCookie := false
	if tok == "" {
		if c, err := r.Cookie("panel_token"); err == nil {
			tok = c.Value
			viaCookie = tok != ""
		}
	}
	// Cookie-authenticated writes need a custom CSRF header: a
	// cross-site simple request cannot set it, so CSRF is refused.
	// Bearer-authenticated API calls are not ambient and pass.
	if viaCookie && r.Method != http.MethodGet && r.Header.Get("X-CSRF-Token") == "" {
		http.Error(w, `{"error":"csrf"}`, http.StatusForbidden)
		return Session{}, false
	}
	sess, ok := p.Sessions[tok]
	if !ok || tok == "" || p.now().After(sess.ExpiresAt) {
		http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
		return Session{}, false
	}
	return sess, true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	switch {
	case err == service.ErrNotFound:
		code = http.StatusNotFound
	case err == service.ErrForbidden:
		code = http.StatusForbidden
	case err == service.ErrConfirmNeeded:
		code = http.StatusPreconditionRequired
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

// --- API ---

func (p *Panel) apiDashboard(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	inst, _ := p.Store.Instance(sess.InstanceID)
	active, participants, openFlags := 0, 0, 0
	for _, c := range p.Svc.Campaigns(sess.InstanceID) {
		if c.Status == domain.StatusActive {
			active++
		}
		participants += len(p.Svc.Participants(sess.InstanceID, c.ID))
		for _, f := range p.Svc.Flags(sess.InstanceID, c.ID) {
			if f.Status == "open" {
				openFlags++
			}
		}
	}
	writeJSON(w, map[string]any{
		"instance_id": sess.InstanceID, "plan": inst.EffectivePlan(p.now()),
		"active_campaigns": active, "participants": participants, "open_flags": openFlags,
		"limits": domain.LimitsFor(inst.EffectivePlan(p.now())),
	})
}

func (p *Panel) apiListCampaigns(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	writeJSON(w, p.Svc.Campaigns(sess.InstanceID))
}

type createReq struct {
	Title            string           `json:"title"`
	Description      string           `json:"description"`
	PrizeText        string           `json:"prize_text"`
	WinnersCount     int              `json:"winners_count"`
	StartsAt         time.Time        `json:"starts_at"`
	EndsAt           time.Time        `json:"ends_at"`
	Timezone         string           `json:"timezone"`
	Channels         []domain.Channel `json:"channels"`
	BaseTickets      int              `json:"base_tickets"`
	InvitePoints     int              `json:"invite_points"`
	InviteCapPerUser int              `json:"invite_cap_per_user"`
}

func (p *Panel) apiCreateCampaign(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	var req createReq
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, service.ErrInvalid)
		return
	}
	c, err := p.Svc.CreateCampaign(r.Context(), sess.InstanceID, sess.UserID, service.CreateCampaignInput{
		Title: req.Title, Description: req.Description, PrizeText: req.PrizeText,
		WinnersCount: req.WinnersCount, StartsAt: req.StartsAt, EndsAt: req.EndsAt,
		Timezone: req.Timezone, Channels: req.Channels, BaseTickets: req.BaseTickets,
		InvitePoints: req.InvitePoints, InviteCapPerUser: req.InviteCapPerUser,
	})
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, c)
}

func (p *Panel) apiPublish(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	c, err := p.Svc.PublishCampaign(r.Context(), sess.InstanceID, r.PathValue("id"), sess.UserID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, c)
}

func (p *Panel) apiClose(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	res, err := p.Svc.CloseAndDraw(r.Context(), sess.InstanceID, r.PathValue("id"), sess.UserID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, res)
}

func (p *Panel) apiCancel(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	var req struct {
		Confirmed bool   `json:"confirmed"`
		Reason    string `json:"reason"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)
	if err := p.Svc.CancelCampaign(sess.InstanceID, r.PathValue("id"), sess.UserID, req.Confirmed, req.Reason); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) apiCampaignDetail(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	c, err := p.Svc.Campaign(sess.InstanceID, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{
		"campaign": c, "leaderboard": p.Svc.Leaderboard(sess.InstanceID, id),
		"claims": p.Svc.Claims(sess.InstanceID, id),
	})
}

func (p *Panel) apiParticipants(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if _, err := p.Svc.Campaign(sess.InstanceID, id); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, p.Svc.Participants(sess.InstanceID, id))
}

func (p *Panel) apiParticipantsCSV(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	inst, _ := p.Store.Instance(sess.InstanceID)
	if !domain.LimitsFor(inst.EffectivePlan(p.now())).CSVExport {
		writeErr(w, service.ErrPlanLimit)
		return
	}
	id := r.PathValue("id")
	if _, err := p.Svc.Campaign(sess.InstanceID, id); err != nil {
		writeErr(w, err)
		return
	}
	p.Store.AppendAudit(&domain.AuditEntry{InstanceID: sess.InstanceID, ActorID: sess.UserID,
		Action: "participants.csv_export", Target: id, At: p.now()})
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	cw := csv.NewWriter(w)
	_ = cw.Write([]string{"telegram_id", "display_name", "invited_by", "status", "joined_at"})
	for _, part := range p.Svc.Participants(sess.InstanceID, id) {
		_ = cw.Write([]string{strconv.FormatInt(part.TelegramID, 10), part.DisplayName,
			strconv.FormatInt(part.InvitedBy, 10), part.Status, part.JoinedAt.Format(time.RFC3339)})
	}
	cw.Flush()
}

// apiAuditBundle بسته ممیزی عمومی قرعه است؛ هر کسی می‌تواند بازاجرا کند.
func (p *Panel) apiAuditBundle(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	res, err := p.Svc.DrawResult(sess.InstanceID, id)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]any{
		"commitment": res.Commitment, "snapshot": res.Snapshot, "snapshot_hash": res.SnapshotHash,
		"seed_revealed": res.SeedRevealed, "winners": res.Winners, "alternates": res.Alternates,
		"verified": draw.Verify(res.Commitment, res.SeedRevealed, res.Snapshot, append(append([]int64{}, res.Winners...), res.Alternates...)),
	})
}

func (p *Panel) apiFlags(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	writeJSON(w, p.Svc.Flags(sess.InstanceID, r.PathValue("id")))
}

func (p *Panel) apiDisqualify(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	var req struct {
		TelegramID int64  `json:"telegram_id"`
		Confirmed  bool   `json:"confirmed"`
		Reason     string `json:"reason"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)
	if err := p.Svc.Disqualify(r.Context(), sess.InstanceID, r.PathValue("id"), sess.UserID, req.TelegramID, req.Confirmed, req.Reason); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) apiDeliver(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	var req struct {
		Rank      int  `json:"rank"`
		Confirmed bool `json:"confirmed"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req)
	if err := p.Svc.MarkDelivered(r.Context(), sess.InstanceID, r.PathValue("id"), sess.UserID, req.Rank, req.Confirmed); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (p *Panel) apiSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	inst, _ := p.Store.Instance(sess.InstanceID)
	writeJSON(w, map[string]any{"settings": inst.Settings, "default_lang": inst.DefaultLang, "ads_approved": inst.AdsApproved})
}

func (p *Panel) apiUpdateSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	inst, _ := p.Store.Instance(sess.InstanceID)
	if sess.UserID != inst.OwnerID {
		writeErr(w, service.ErrForbidden)
		return
	}
	var req struct {
		Settings    domain.Settings `json:"settings"`
		DefaultLang string          `json:"default_lang"`
		AdsApproved bool            `json:"ads_approved"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, service.ErrInvalid)
		return
	}
	// اعتبارسنجی بازه‌ها؛ مقدار بی‌معنا ذخیره نمی‌شود.
	s := req.Settings
	if s.ClaimWindowHours < 1 || s.ClaimWindowHours > 720 || s.RetentionHours < 1 || s.RetentionHours > 720 ||
		s.RevokeWindowHours < s.RetentionHours || s.RevokeWindowHours > 1440 {
		writeErr(w, service.ErrInvalid)
		return
	}
	inst.Settings = s
	if req.DefaultLang == "fa" || req.DefaultLang == "en" {
		inst.DefaultLang = req.DefaultLang
	}
	inst.AdsApproved = req.AdsApproved
	_ = p.Store.PutInstance(inst)
	p.Store.AppendAudit(&domain.AuditEntry{InstanceID: sess.InstanceID, ActorID: sess.UserID,
		Action: "settings.update", At: p.now()})
	writeJSON(w, map[string]bool{"ok": true})
}

// --- صفحه‌های اصلی (SSR سبک؛ فرانت کامل روی همین API) ---

func (p *Panel) page(w http.ResponseWriter, r *http.Request, title, body string) {
	lang, dir := "fa", "rtl"
	if r.URL.Query().Get("lang") == "en" {
		lang, dir = "en", "ltr"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="%s" dir="%s"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title>
<style>body{font-family:system-ui,sans-serif;margin:0;background:#0f1115;color:#e8eaed}
main{max-width:960px;margin:auto;padding:20px}nav a{color:#8ab4f8;margin-inline-end:16px}
.card{background:#1a1d24;border-radius:14px;padding:16px;margin:12px 0}table{width:100%%;border-collapse:collapse}
td,th{padding:8px;border-bottom:1px solid #2a2e38;text-align:start}</style></head>
<body><main><nav><a href="/">داشبورد</a><a href="/campaigns">کمپین‌ها</a><a href="/settings">تنظیمات</a></nav>%s</main></body></html>`,
		lang, dir, html.EscapeString(title), body)
}

func (p *Panel) pageDashboard(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	active, participants := 0, 0
	for _, c := range p.Svc.Campaigns(sess.InstanceID) {
		if c.Status == domain.StatusActive {
			active++
		}
		participants += len(p.Svc.Participants(sess.InstanceID, c.ID))
	}
	p.page(w, r, "داشبورد قرعه‌کشی", fmt.Sprintf(
		`<h1>🎁 داشبورد قرعه‌کشی</h1><div class="card">کمپین فعال: %d<br>شرکت‌کننده: %d</div>`, active, participants))
}

func (p *Panel) pageCampaigns(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	var sb strings.Builder
	sb.WriteString("<h1>کمپین‌ها</h1><div class=\"card\"><table><tr><th>عنوان</th><th>جایزه</th><th>وضعیت</th><th>شرکت‌کننده</th></tr>")
	for _, c := range p.Svc.Campaigns(sess.InstanceID) {
		fmt.Fprintf(&sb, "<tr><td>%s</td><td>%s</td><td>%s</td><td>%d</td></tr>",
			html.EscapeString(c.Title), html.EscapeString(c.PrizeText), c.Status,
			len(p.Svc.Participants(sess.InstanceID, c.ID)))
	}
	sb.WriteString("</table></div>")
	p.page(w, r, "کمپین‌ها", sb.String())
}

func (p *Panel) pageSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := p.auth(w, r)
	if !ok {
		return
	}
	inst, _ := p.Store.Instance(sess.InstanceID)
	s := inst.Settings
	p.page(w, r, "تنظیمات", fmt.Sprintf(`<h1>⚙️ تنظیمات</h1>
<div class="card"><h3>کمپین</h3>مهلت ادعای جایزه: %d ساعت<br>قطعی‌شدن امتیاز دعوت: %d ساعت<br>پنجره ابطال: %d ساعت</div>
<div class="card"><h3>ظاهر و متن‌ها</h3>زبان پیش‌فرض: %s</div>
<div class="card"><h3>تبلیغات</h3>تأیید تبلیغ شبکه: %v</div>`,
		s.ClaimWindowHours, s.RetentionHours, s.RevokeWindowHours, html.EscapeString(inst.DefaultLang), inst.AdsApproved))
}
