// Package panel is the separate web panel for one shop bot: JSON API plus
// the main pages (dashboard, catalog/pricing, orders, settings). Auth is a
// short-lived HMAC token carrying instance_id; every handler is scoped by
// that claim, so one shop can never read or change another. Sensitive
// delivery data is masked; supplier identity/prices never appear here.
package panel

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/mask"
	"github.com/mrjvadi/products/digital-shop/internal/service"
	"github.com/mrjvadi/products/digital-shop/internal/store"
)

// Panel serves one product's panel; the instance comes from the token.
type Panel struct {
	svc    *service.Service
	store  store.Store
	secret []byte // panel signing secret, from platform config; never logged
	now    func() time.Time
}

func New(svc *service.Service, st store.Store, secret []byte) *Panel {
	return &Panel{svc: svc, store: st, secret: secret, now: time.Now}
}

// IssueToken mints a panel token for an instance (called by the platform
// console after owner auth). Tokens expire; there is no long-lived key.
func (p *Panel) IssueToken(instanceID string, ttl time.Duration) string {
	payload := fmt.Sprintf("%s.%d", instanceID, p.now().Add(ttl).Unix())
	mac := hmac.New(sha256.New, p.secret)
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString([]byte(payload)) + "." +
		base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func (p *Panel) verify(token string) (instanceID string, ok bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", false
	}
	mac := hmac.New(sha256.New, p.secret)
	mac.Write(raw)
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(sig, mac.Sum(nil)) {
		return "", false
	}
	fields := strings.Split(string(raw), ".")
	if len(fields) != 2 {
		return "", false
	}
	exp, err := strconv.ParseInt(fields[1], 10, 64)
	if err != nil || p.now().Unix() > exp {
		return "", false // expired: fail-closed
	}
	if _, exists := p.store.Instance(fields[0]); !exists {
		return "", false
	}
	return fields[0], true
}

// Handler returns the panel mux.
func (p *Panel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", p.page)
	mux.HandleFunc("GET /api/dashboard", p.auth(p.dashboard))
	mux.HandleFunc("GET /api/catalog", p.auth(p.catalog))
	mux.HandleFunc("POST /api/catalog/{sku}", p.auth(p.updateListing))
	mux.HandleFunc("GET /api/orders", p.auth(p.orders))
	mux.HandleFunc("GET /api/settings", p.auth(p.getSettings))
	mux.HandleFunc("POST /api/settings", p.auth(p.saveSettings))
	return mux
}

type handler func(w http.ResponseWriter, r *http.Request, instanceID string)

func (p *Panel) auth(h handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		instanceID, ok := p.verify(token)
		if !ok {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		h(w, r, instanceID)
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (p *Panel) dashboard(w http.ResponseWriter, _ *http.Request, instanceID string) {
	inst, _ := p.store.Instance(instanceID)
	orders := p.store.Orders(instanceID)
	var delivered, refunded, open int
	var revenueNano int64 // owner's own sales total; platform takes no cut
	for _, o := range orders {
		switch o.State {
		case domain.StateDelivered:
			delivered++
			revenueNano += o.Price.Minor
		case domain.StateFailedRefunded:
			refunded++
		default:
			if !o.State.Final() {
				open++
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"shop": inst.ShopName, "plan": inst.Plan,
		"orders_total": len(orders), "delivered": delivered,
		"refunded": refunded, "open": open,
		"revenue_ton_nano": revenueNano,
		"note":             "قیمت‌های کاتالوگ نیازمند تست واقعی‌اند؛ تأمین‌کننده‌ای وصل نیست.",
	})
}

func (p *Panel) catalog(w http.ResponseWriter, _ *http.Request, instanceID string) {
	type row struct {
		SKUID      string `json:"sku_id"`
		Category   string `json:"category"`
		TitleFA    string `json:"title_fa"`
		TitleEN    string `json:"title_en"`
		PriceNano  int64  `json:"price_ton_nano"`
		Enabled    bool   `json:"enabled"`
		NeedsPrice bool   `json:"needs_real_price_test"` // نیازمند تست واقعی
	}
	var rows []row
	for _, l := range p.store.Listings(instanceID) {
		sku, ok := domain.SKUByID(l.SKUID)
		if !ok {
			continue
		}
		rows = append(rows, row{l.SKUID, string(sku.Category), sku.TitleFA, sku.TitleEN,
			l.Price.Minor, l.Enabled, sku.NeedsPrice})
	}
	writeJSON(w, http.StatusOK, rows)
}

// updateListing sets the owner's price / on-off for one SKU of THIS
// instance only.
func (p *Panel) updateListing(w http.ResponseWriter, r *http.Request, instanceID string) {
	skuID := r.PathValue("sku")
	l, ok := p.store.Listing(instanceID, skuID)
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	var body struct {
		PriceNano *int64 `json:"price_ton_nano"`
		Enabled   *bool  `json:"enabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return
	}
	if body.PriceNano != nil {
		if *body.PriceNano <= 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "price must be positive"})
			return
		}
		l.Price = domain.TON(*body.PriceNano)
	}
	if body.Enabled != nil {
		l.Enabled = *body.Enabled
	}
	if err := p.store.SaveListing(l); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sku_id": skuID, "enabled": l.Enabled, "price_ton_nano": l.Price.Minor})
}

func (p *Panel) orders(w http.ResponseWriter, _ *http.Request, instanceID string) {
	type row struct {
		ID         string `json:"id"`
		SKUID      string `json:"sku_id"`
		State      string `json:"state"`
		PriceNano  int64  `json:"price_ton_nano"`
		Recipient  string `json:"recipient_masked"`
		Secret     string `json:"delivery_masked"`
		FailReason string `json:"fail_reason,omitempty"`
		CreatedAt  string `json:"created_at"`
	}
	var rows []row
	for _, o := range p.store.Orders(instanceID) {
		r := row{ID: o.ID, SKUID: o.SKUID, State: string(o.State), PriceNano: o.Price.Minor,
			FailReason: o.FailReason, CreatedAt: o.CreatedAt.Format(time.RFC3339)}
		if o.Recipient != "" {
			r.Recipient = mask.Username(o.Recipient)
		}
		if o.DeliverySecret != "" {
			r.Secret = mask.Secret(o.DeliverySecret) // never the full code
		}
		rows = append(rows, r)
	}
	writeJSON(w, http.StatusOK, rows)
}

// Settings are grouped exactly as in the bot (UX standard §11):
// appearance & texts / sales limits / delivery & support.
func (p *Panel) getSettings(w http.ResponseWriter, _ *http.Request, instanceID string) {
	s := p.store.Settings(instanceID)
	writeJSON(w, http.StatusOK, map[string]any{
		"appearance":   map[string]string{"welcome_fa": s.WelcomeFA, "welcome_en": s.WelcomeEN},
		"sales_limits": map[string]int64{"max_order_ton_nano": s.MaxOrderTON, "daily_order_cap": int64(s.DailyOrderCap), "buyer_daily_cap": int64(s.BuyerDailyCap)},
		"delivery":     map[string]string{"support_username": s.SupportUsername},
	})
}

func (p *Panel) saveSettings(w http.ResponseWriter, r *http.Request, instanceID string) {
	var body struct {
		WelcomeFA       *string `json:"welcome_fa"`
		WelcomeEN       *string `json:"welcome_en"`
		MaxOrderTON     *int64  `json:"max_order_ton_nano"`
		DailyOrderCap   *int    `json:"daily_order_cap"`
		BuyerDailyCap   *int    `json:"buyer_daily_cap"`
		SupportUsername *string `json:"support_username"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "bad json"})
		return
	}
	s := p.store.Settings(instanceID)
	if body.WelcomeFA != nil {
		s.WelcomeFA = *body.WelcomeFA
	}
	if body.WelcomeEN != nil {
		s.WelcomeEN = *body.WelcomeEN
	}
	if body.MaxOrderTON != nil && *body.MaxOrderTON >= 0 {
		s.MaxOrderTON = *body.MaxOrderTON
	}
	if body.DailyOrderCap != nil && *body.DailyOrderCap >= 0 {
		s.DailyOrderCap = *body.DailyOrderCap
	}
	if body.BuyerDailyCap != nil && *body.BuyerDailyCap >= 0 {
		s.BuyerDailyCap = *body.BuyerDailyCap
	}
	if body.SupportUsername != nil {
		s.SupportUsername = *body.SupportUsername
	}
	p.store.SaveSettings(s)
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

// page is the minimal RTL/LTR-aware shell; data comes from the API above.
func (p *Panel) page(w http.ResponseWriter, r *http.Request) {
	lang, dir := "fa", "rtl"
	if r.URL.Query().Get("lang") == "en" {
		lang, dir = "en", "ltr"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<!doctype html><html lang="%s" dir="%s"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>Digital Shop Panel</title></head><body>
<h1>🛍 %s</h1>
<nav><a href="?lang=fa">🇮🇷 فارسی</a> · <a href="?lang=en">🇬🇧 English</a></nav>
<section id="dashboard"></section><section id="catalog"></section>
<section id="orders"></section><section id="settings"></section>
<script>
// Token arrives from the platform console (short-lived, instance-scoped).
const t=new URLSearchParams(location.search).get('token')||'';
const h={Authorization:'Bearer '+t};
for(const id of ['dashboard','catalog','orders','settings']){
  fetch('/api/'+id,{headers:h}).then(r=>r.json()).then(d=>{
    document.getElementById(id).innerHTML='<h2>'+id+'</h2><pre>'+
      JSON.stringify(d,null,2).replace(/</g,'&lt;')+'</pre>';
  });
}
</script></body></html>`, lang, dir, map[string]string{"fa": "پنل فروشگاه دیجیتال", "en": "Digital Shop Panel"}[lang])
}
