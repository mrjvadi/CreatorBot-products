// Package web is the bot owner's separate web panel — full and
// professional like the existing products, not a stub: dashboard
// stats, private-archive management, search insights (top and
// missed queries), bot settings, plan/quota. fa/en with RTL/LTR.
// Auth is enforced here, fail-closed: a per-instance panel token with
// expiry is required for every route and CSRF for every POST. The
// instance is fixed per panel process and never taken from the request.
package web

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/music-bot/internal/domain"
	"github.com/mrjvadi/products/music-bot/internal/service"
	"github.com/mrjvadi/products/music-bot/internal/store"
)

type Panel struct {
	Svc      *service.Service
	Store    *store.Store
	Instance string
	Plan     domain.Plan
	// Token/CSRF/Expiry are per-instance panel credentials. Empty or
	// expired token = 401 for everything (fail-closed).
	Token       string
	CSRF        string
	TokenExpiry time.Time
	Now         func() time.Time
}

func (p *Panel) authorized(r *http.Request) bool {
	if p.Token == "" || p.Instance == "" {
		return false
	}
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	if !p.TokenExpiry.IsZero() && now().After(p.TokenExpiry) {
		return false
	}
	got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if got == "" {
		if c, err := r.Cookie("panel_token"); err == nil {
			got = c.Value
		}
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(p.Token)) == 1
}

func (p *Panel) csrfOK(r *http.Request) bool {
	if p.CSRF == "" {
		return false
	}
	got := r.Header.Get("X-CSRF-Token")
	if got == "" {
		got = r.FormValue("csrf")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(p.CSRF)) == 1
}

func (p *Panel) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !p.authorized(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && !p.csrfOK(r) {
			http.Error(w, "csrf", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var labels = map[string]map[string]string{
	"fa": {"title": "پنل ربات موسیقی", "dashboard": "داشبورد", "private": "آرشیو خصوصی من",
		"insights": "جست‌وجوها", "settings": "تنظیمات ربات", "plan": "پلن و سهمیه",
		"searches_today": "جست‌وجوی امروز", "deliveries_today": "تحویل امروز",
		"private_count": "آهنگ خصوصی", "top_queries": "پرتکرارترین جست‌وجوها",
		"missed": "جست‌وجوهای بی‌نتیجه (این‌ها را اضافه کن)", "add_track": "افزودن آهنگ",
		"track_title": "نام آهنگ", "artist": "خواننده", "album": "آلبوم", "genre": "ژانر",
		"lyrics": "متن آهنگ", "save": "ذخیره", "delete": "حذف", "welcome": "متن خوش‌آمد",
		"default_lang": "زبان پیش‌فرض", "default_quality": "کیفیت پیش‌فرض",
		"ads_approved": "تبلیغ تأییدشده من فعال باشد", "ads_free_note": "در پلن رایگان تبلیغ پلتفرم اجباری است و قابل حذف نیست.",
		"central_note": "آرشیو مرکزی پلتفرم به رباتت وصل است؛ آهنگ‌های خصوصی فقط در ربات تو دیده می‌شوند."},
	"en": {"title": "Music Bot Panel", "dashboard": "Dashboard", "private": "My private archive",
		"insights": "Searches", "settings": "Bot settings", "plan": "Plan & quota",
		"searches_today": "Searches today", "deliveries_today": "Deliveries today",
		"private_count": "Private tracks", "top_queries": "Top searches",
		"missed": "Missed searches (add these)", "add_track": "Add track",
		"track_title": "Title", "artist": "Artist", "album": "Album", "genre": "Genre",
		"lyrics": "Lyrics", "save": "Save", "delete": "Delete", "welcome": "Welcome text",
		"default_lang": "Default language", "default_quality": "Default quality",
		"ads_approved": "Show ads I approve", "ads_free_note": "On the free plan, platform ads are mandatory and cannot be removed.",
		"central_note": "The platform central archive is connected to your bot; private tracks appear only in your bot."},
}

func (p *Panel) lang(r *http.Request) string {
	if r.URL.Query().Get("lang") == "en" {
		return "en"
	}
	return "fa"
}

func (p *Panel) page(w http.ResponseWriter, lang, active, body string) {
	dir := "rtl"
	if lang == "en" {
		dir = "ltr"
	}
	L := labels[lang]
	nav := ""
	for _, item := range []struct{ key, href string }{
		{"dashboard", "/"}, {"private", "/private"}, {"insights", "/insights"},
		{"settings", "/settings"}, {"plan", "/plan"},
	} {
		cls := ""
		if item.key == active {
			cls = " class=\"active\""
		}
		nav += fmt.Sprintf("<a%s href=\"%s?lang=%s\">%s</a>", cls, item.href, lang, L[item.key])
	}
	fmt.Fprintf(w, `<!doctype html><html lang="%s" dir="%s"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><title>%s</title>
<style>body{font-family:system-ui,sans-serif;margin:0;background:#0f1115;color:#e8eaf0}
header{padding:16px 20px;background:#171a21}nav{display:flex;gap:8px;flex-wrap:wrap;padding:12px 20px}
nav a{color:#c9cedb;text-decoration:none;padding:8px 14px;border-radius:999px;background:#1d212b}
nav a.active{background:#6c5ce7;color:#fff}main{padding:8px 20px 32px;max-width:960px;margin:auto}
.card{background:#171a21;border:1px solid #262b38;border-radius:16px;padding:18px;margin:12px 0}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:12px}
.big{font-size:32px;font-weight:700}input,textarea,select{width:100%%;padding:10px;margin:6px 0 12px;
border-radius:10px;border:1px solid #333a4d;background:#0f1115;color:#e8eaf0;box-sizing:border-box}
button{background:#6c5ce7;color:#fff;border:0;padding:10px 18px;border-radius:10px;cursor:pointer}
table{width:100%%;border-collapse:collapse}td,th{padding:8px;border-bottom:1px solid #262b38;text-align:start}
.muted{color:#9aa3b5}</style></head><body><header><h1>🎵 %s</h1>
<p class="muted">%s</p></header><nav>%s</nav><main>%s</main></body></html>`,
		lang, dir, L["title"], L["title"], L["central_note"], nav, body)
}

func esc(s string) string { return template.HTMLEscapeString(s) }

func (p *Panel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", p.dashboard)
	mux.HandleFunc("/private", p.privatePage)
	mux.HandleFunc("/private/add", p.privateAdd)
	mux.HandleFunc("/private/delete", p.privateDelete)
	mux.HandleFunc("/insights", p.insights)
	mux.HandleFunc("/settings", p.settingsPage)
	mux.HandleFunc("/plan", p.planPage)
	mux.HandleFunc("/api/stats", p.apiStats)
	return p.auth(mux)
}

func (p *Panel) dashboard(w http.ResponseWriter, r *http.Request) {
	lang := p.lang(r)
	L := labels[lang]
	searches, deliveries := p.Store.Usage(p.Instance)
	body := fmt.Sprintf(`<div class="grid">
<div class="card"><div class="muted">%s</div><div class="big">%d</div></div>
<div class="card"><div class="muted">%s</div><div class="big">%d</div></div>
<div class="card"><div class="muted">%s</div><div class="big">%d / %d</div></div>
<div class="card"><div class="muted">%s</div><div class="big">%s</div></div></div>`,
		L["searches_today"], searches, L["deliveries_today"], deliveries,
		L["private_count"], len(p.Store.PrivateTracks(p.Instance)), p.Plan.PrivateTrackCap,
		L["plan"], esc(p.Plan.Name))
	p.page(w, lang, "dashboard", body)
}

func (p *Panel) privatePage(w http.ResponseWriter, r *http.Request) {
	lang := p.lang(r)
	L := labels[lang]
	var rows strings.Builder
	for _, t := range p.Store.PrivateTracks(p.Instance) {
		fmt.Fprintf(&rows, `<tr><td>%s</td><td>%s</td><td>%s</td>
<td><form method="post" action="/private/delete?lang=%s">
<input type="hidden" name="csrf" value="%s"><input type="hidden" name="id" value="%s"><button>%s</button></form></td></tr>`,
			esc(t.Title), esc(t.Artist), esc(t.Album), lang, esc(p.CSRF), esc(t.ID), L["delete"])
	}
	body := fmt.Sprintf(`<div class="card"><h2>%s</h2>
<form method="post" action="/private/add?lang=%s"><input type="hidden" name="csrf" value="%s">
<label>%s<input name="title" required></label>
<label>%s<input name="artist" required></label>
<label>%s<input name="album"></label>
<label>%s<input name="genre"></label>
<label>%s<textarea name="lyrics" rows="3"></textarea></label>
<button>%s</button></form></div>
<div class="card"><table>%s</table></div>`,
		L["add_track"], lang, esc(p.CSRF), L["track_title"], L["artist"], L["album"],
		L["genre"], L["lyrics"], L["save"], rows.String())
	p.page(w, lang, "private", body)
}

func (p *Panel) privateAdd(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	_, err := p.Svc.AddPrivate(p.Instance, domain.Track{
		Title: r.FormValue("title"), Artist: r.FormValue("artist"),
		Album: r.FormValue("album"), Genre: r.FormValue("genre"),
		Lyrics:    r.FormValue("lyrics"),
		Qualities: []domain.Quality{domain.Quality128, domain.Quality320},
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/private?lang="+p.lang(r), http.StatusSeeOther)
}

func (p *Panel) privateDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method", http.StatusMethodNotAllowed)
		return
	}
	_ = p.Store.RemovePrivate(p.Instance, r.FormValue("id"))
	http.Redirect(w, r, "/private?lang="+p.lang(r), http.StatusSeeOther)
}

func (p *Panel) insights(w http.ResponseWriter, r *http.Request) {
	lang := p.lang(r)
	L := labels[lang]
	list := func(entries []store.SearchEntry) string {
		var b strings.Builder
		for _, e := range entries {
			fmt.Fprintf(&b, "<tr><td>%s</td><td>%d</td></tr>", esc(e.Query), e.At)
		}
		return b.String()
	}
	body := fmt.Sprintf(`<div class="card"><h2>%s</h2><table>%s</table></div>
<div class="card"><h2>%s</h2><table>%s</table></div>`,
		L["top_queries"], list(p.Store.TopQueries(p.Instance, 20, false)),
		L["missed"], list(p.Store.TopQueries(p.Instance, 20, true)))
	p.page(w, lang, "insights", body)
}

func (p *Panel) settingsPage(w http.ResponseWriter, r *http.Request) {
	lang := p.lang(r)
	L := labels[lang]
	if r.Method == http.MethodPost {
		q, _ := strconv.Atoi(r.FormValue("quality"))
		p.Store.PutSettings(p.Instance, store.Settings{
			WelcomeFA: r.FormValue("welcome_fa"), WelcomeEN: r.FormValue("welcome_en"),
			DefaultLang: r.FormValue("default_lang"), DefaultQuality: q,
			AdsApproved: r.FormValue("ads") == "on" && !p.Plan.MandatoryAds,
		})
		http.Redirect(w, r, "/settings?lang="+lang, http.StatusSeeOther)
		return
	}
	st := p.Store.GetSettings(p.Instance)
	ads := ""
	if p.Plan.MandatoryAds {
		ads = fmt.Sprintf(`<p class="muted">%s</p>`, L["ads_free_note"])
	} else {
		checked := ""
		if st.AdsApproved {
			checked = " checked"
		}
		ads = fmt.Sprintf(`<label><input type="checkbox" name="ads"%s style="width:auto"> %s</label>`, checked, L["ads_approved"])
	}
	body := fmt.Sprintf(`<div class="card"><form method="post" action="/settings?lang=%s"><input type="hidden" name="csrf" value="%s">
<label>%s (fa)<textarea name="welcome_fa" rows="2">%s</textarea></label>
<label>%s (en)<textarea name="welcome_en" rows="2">%s</textarea></label>
<label>%s<select name="default_lang"><option value="fa">فارسی</option>
<option value="en">English</option></select></label>
<label>%s<select name="quality"><option value="128">128</option>
<option value="320">320</option></select></label>%s<br><br>
<button>%s</button></form></div>`,
		lang, esc(p.CSRF), L["welcome"], esc(st.WelcomeFA), L["welcome"], esc(st.WelcomeEN),
		L["default_lang"], L["default_quality"], ads, L["save"])
	p.page(w, lang, "settings", body)
}

func (p *Panel) planPage(w http.ResponseWriter, r *http.Request) {
	lang := p.lang(r)
	L := labels[lang]
	searches, deliveries := p.Store.Usage(p.Instance)
	body := fmt.Sprintf(`<div class="card"><h2>%s: %s</h2>
<p>%s: %d / %d</p><p>%s: %d / %d</p><p>%s: %d / %d</p>
<p class="muted">TON · botpay</p></div>`,
		L["plan"], esc(p.Plan.Name),
		L["searches_today"], searches, p.Plan.SearchPerDay,
		L["deliveries_today"], deliveries, p.Plan.DeliverPerDay,
		L["private_count"], len(p.Store.PrivateTracks(p.Instance)), p.Plan.PrivateTrackCap)
	p.page(w, lang, "plan", body)
}

func (p *Panel) apiStats(w http.ResponseWriter, r *http.Request) {
	searches, deliveries := p.Store.Usage(p.Instance)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"instance": p.Instance, "plan": p.Plan.Name,
		"searches_today": searches, "deliveries_today": deliveries,
		"private_tracks": len(p.Store.PrivateTracks(p.Instance)),
	})
}
