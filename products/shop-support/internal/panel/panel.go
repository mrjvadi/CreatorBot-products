// Package panel is the per-shop web panel: JSON API plus the main pages
// (dashboard, products, orders, tickets, buyers/CRM, channel drafts,
// settings). Access is a signed, expiring token minted by the platform
// console hub; the token carries the instance_id, so one shop's panel
// can never read another's data. Secrets are never rendered.
package panel

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"time"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/i18n"
	"github.com/mrjvadi/products/shop-support/internal/security"
	"github.com/mrjvadi/products/shop-support/internal/service"
)

// Notifier pushes durable buyer messages (ticket reply, delivery).
type Notifier interface {
	NotifyTicketReply(ctx context.Context, instance string, buyerID int64, ticketID, text string)
	NotifyDelivered(ctx context.Context, instance string, order domain.Order)
}

// Panel wires the service behind token auth.
type Panel struct {
	Svc      *service.Service
	Secret   []byte
	Notifier Notifier
	Now      func() time.Time
}

func (p *Panel) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// Handler returns the panel mux.
func (p *Panel) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", p.auth(p.page))
	mux.HandleFunc("GET /api/dashboard", p.auth(p.dashboard))
	mux.HandleFunc("GET /api/products", p.auth(p.listProducts))
	mux.HandleFunc("POST /api/products", p.auth(p.createProduct))
	mux.HandleFunc("POST /api/products/{id}/publish", p.auth(p.publishProduct))
	mux.HandleFunc("POST /api/products/{id}/archive", p.auth(p.archiveProduct))
	mux.HandleFunc("POST /api/products/{id}/stock", p.auth(p.addStock))
	mux.HandleFunc("GET /api/orders", p.auth(p.listOrders))
	mux.HandleFunc("POST /api/orders/{id}/deliver", p.auth(p.deliverOrder))
	mux.HandleFunc("POST /api/orders/{id}/cancel", p.auth(p.cancelOrder))
	mux.HandleFunc("GET /api/tickets", p.auth(p.listTickets))
	mux.HandleFunc("POST /api/tickets/{id}/reply", p.auth(p.replyTicket))
	mux.HandleFunc("POST /api/tickets/{id}/close", p.auth(p.closeTicket))
	mux.HandleFunc("GET /api/buyers", p.auth(p.listBuyers))
	mux.HandleFunc("GET /api/drafts", p.auth(p.listDrafts))
	mux.HandleFunc("POST /api/drafts/{id}/approve", p.auth(p.approveDraft))
	mux.HandleFunc("POST /api/drafts/{id}/reject", p.auth(p.rejectDraft))
	mux.HandleFunc("GET /api/settings", p.auth(p.getSettings))
	mux.HandleFunc("PUT /api/settings", p.auth(p.putSettings))
	return mux
}

type handlerFunc func(w http.ResponseWriter, r *http.Request, instance, role string)

// auth verifies the bearer token, fail-closed: no secret, bad
// signature or expired token => 401, never a default instance.
func (p *Panel) auth(next handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := "" // Bearer header only: a token in the URL leaks via logs/history
		if h := r.Header.Get("Authorization"); len(h) > 7 && h[:7] == "Bearer " {
			token = h[7:]
		}
		instance, role, err := security.VerifyToken(p.Secret, token, p.now())
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
			return
		}
		if r.Method != http.MethodGet && role != "owner" && role != "admin" {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		next(w, r, instance, role)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, service.ErrNotFound):
		status = http.StatusNotFound
	case errors.Is(err, service.ErrInvalid), errors.Is(err, service.ErrOutOfStock):
		status = http.StatusBadRequest
	case errors.Is(err, service.ErrForbidden):
		status = http.StatusForbidden
	case errors.Is(err, service.ErrPlanLimit), errors.Is(err, service.ErrPlanUnknown), errors.Is(err, service.ErrState):
		status = http.StatusConflict
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

func (p *Panel) dashboard(w http.ResponseWriter, r *http.Request, instance, _ string) {
	orders := p.Svc.Orders(instance, 0)
	openTickets := 0
	for _, t := range p.Svc.Tickets(instance, 0) {
		if t.Status != domain.TicketClosed {
			openTickets++
		}
	}
	pending := 0
	var revenue int64
	for _, o := range orders {
		if o.Status == domain.OrderPendingPayment || o.Status == domain.OrderDelivering {
			pending++
		}
		if !o.PaidAt.IsZero() {
			revenue += o.Total
		}
	}
	plan, _ := p.Svc.Plan(r.Context(), instance)
	writeJSON(w, http.StatusOK, map[string]any{
		"instance_id": instance, "products": len(p.Svc.Products(instance, "", false)),
		"orders": len(orders), "pending_orders": pending, "open_tickets": openTickets,
		"buyers": len(p.Svc.Buyers(instance)), "paid_total": revenue,
		"pending_drafts": len(p.Svc.Drafts(instance, "pending")), "plan": plan,
	})
}

func (p *Panel) listProducts(w http.ResponseWriter, _ *http.Request, instance, _ string) {
	writeJSON(w, http.StatusOK, p.Svc.Products(instance, "", false))
}

func (p *Panel) createProduct(w http.ResponseWriter, r *http.Request, instance, _ string) {
	var in service.ProductInput
	if err := decode(r, &in); err != nil {
		writeErr(w, service.ErrInvalid)
		return
	}
	prod, err := p.Svc.CreateProduct(r.Context(), instance, in)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, prod)
}

func (p *Panel) publishProduct(w http.ResponseWriter, r *http.Request, instance, _ string) {
	if err := p.Svc.PublishProduct(r.Context(), instance, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ok": "published"})
}

func (p *Panel) archiveProduct(w http.ResponseWriter, r *http.Request, instance, _ string) {
	if err := p.Svc.ArchiveProduct(instance, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ok": "archived"})
}

func (p *Panel) addStock(w http.ResponseWriter, r *http.Request, instance, _ string) {
	var in struct {
		Payloads []string `json:"payloads"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, service.ErrInvalid)
		return
	}
	if err := p.Svc.AddStockItems(instance, r.PathValue("id"), in.Payloads); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"added": len(in.Payloads)})
}

func (p *Panel) listOrders(w http.ResponseWriter, _ *http.Request, instance, _ string) {
	writeJSON(w, http.StatusOK, p.Svc.Orders(instance, 0))
}

func (p *Panel) deliverOrder(w http.ResponseWriter, r *http.Request, instance, _ string) {
	var in struct {
		TrackingCode string `json:"tracking_code"`
	}
	_ = decode(r, &in)
	order, err := p.Svc.DeliverManual(r.Context(), instance, r.PathValue("id"), in.TrackingCode)
	if err != nil {
		writeErr(w, err)
		return
	}
	if p.Notifier != nil {
		p.Notifier.NotifyDelivered(r.Context(), instance, order)
	}
	writeJSON(w, http.StatusOK, order)
}

func (p *Panel) cancelOrder(w http.ResponseWriter, r *http.Request, instance, _ string) {
	if err := p.Svc.CancelOrder(r.Context(), instance, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ok": "cancelled"})
}

func (p *Panel) listTickets(w http.ResponseWriter, _ *http.Request, instance, _ string) {
	writeJSON(w, http.StatusOK, p.Svc.Tickets(instance, 0))
}

func (p *Panel) replyTicket(w http.ResponseWriter, r *http.Request, instance, _ string) {
	var in struct {
		Text string `json:"text"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, service.ErrInvalid)
		return
	}
	t, err := p.Svc.ReplyTicket(r.Context(), instance, r.PathValue("id"), "owner", 0, in.Text)
	if err != nil {
		writeErr(w, err)
		return
	}
	if p.Notifier != nil {
		p.Notifier.NotifyTicketReply(r.Context(), instance, t.BuyerID, t.ID, in.Text)
	}
	writeJSON(w, http.StatusOK, t)
}

func (p *Panel) closeTicket(w http.ResponseWriter, r *http.Request, instance, _ string) {
	t, err := p.Svc.CloseTicket(r.Context(), instance, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	if p.Notifier != nil {
		lang := i18n.FA
		p.Notifier.NotifyTicketReply(r.Context(), instance, t.BuyerID, t.ID, i18n.T(lang, "ticket.closed", t.ID))
	}
	writeJSON(w, http.StatusOK, t)
}

func (p *Panel) listBuyers(w http.ResponseWriter, _ *http.Request, instance, _ string) {
	writeJSON(w, http.StatusOK, p.Svc.Buyers(instance))
}

func (p *Panel) listDrafts(w http.ResponseWriter, _ *http.Request, instance, _ string) {
	writeJSON(w, http.StatusOK, p.Svc.Drafts(instance, ""))
}

func (p *Panel) approveDraft(w http.ResponseWriter, r *http.Request, instance, _ string) {
	var in struct {
		Price    *int64 `json:"price"`
		Stock    int    `json:"stock"`
		Delivery string `json:"delivery"`
	}
	if err := decode(r, &in); err != nil {
		writeErr(w, service.ErrInvalid)
		return
	}
	if in.Delivery == "" {
		in.Delivery = domain.DeliveryManual
	}
	prod, err := p.Svc.ApproveDraft(r.Context(), instance, r.PathValue("id"), in.Price, in.Stock, in.Delivery)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, prod)
}

func (p *Panel) rejectDraft(w http.ResponseWriter, r *http.Request, instance, _ string) {
	if err := p.Svc.RejectDraft(instance, r.PathValue("id")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ok": "rejected"})
}

func (p *Panel) getSettings(w http.ResponseWriter, _ *http.Request, instance, _ string) {
	writeJSON(w, http.StatusOK, p.Svc.Settings(instance))
}

func (p *Panel) putSettings(w http.ResponseWriter, r *http.Request, instance, _ string) {
	var set domain.Settings
	if err := decode(r, &set); err != nil {
		writeErr(w, service.ErrInvalid)
		return
	}
	if err := p.Svc.UpdateSettings(instance, set); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"ok": "saved"})
}

// page renders the main panel shell (fa/en, RTL/LTR). Data loads from the
// JSON API above; each section is its own view, dashboard is not
// everything (platform panel UX rules).
func (p *Panel) page(w http.ResponseWriter, r *http.Request, instance, role string) {
	lang := i18n.Normalize(r.URL.Query().Get("lang"))
	if r.URL.Query().Get("lang") == "" {
		lang = i18n.FA
	}
	title := "پنل فروشگاه"
	sections := []string{"داشبورد", "محصول‌ها", "سفارش‌ها", "پشتیبانی", "خریداران (CRM)", "پیش‌نویس‌های کانال", "تنظیمات"}
	if lang == i18n.EN {
		title = "Shop panel"
		sections = []string{"Dashboard", "Products", "Orders", "Support", "Buyers (CRM)", "Channel drafts", "Settings"}
	}
	tmpl := template.Must(template.New("panel").Parse(`<!doctype html>
<html lang="{{.Lang}}" dir="{{.Dir}}"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>body{font-family:system-ui,sans-serif;margin:0;background:#0f1115;color:#eee}
nav{display:flex;gap:.5rem;flex-wrap:wrap;padding:1rem}nav a{color:#9ecbff}
main{padding:1rem;max-width:60rem;margin:auto}pre{white-space:pre-wrap}</style></head>
<body><nav>{{range .Sections}}<a href="#">{{.}}</a>{{end}}
<a href="?lang={{.OtherLang}}">{{.OtherLang}}</a></nav>
<main><h1>{{.Title}}</h1><p>{{.Instance}} · {{.Role}}</p><pre id="dash">…</pre></main>
<script>
let token=sessionStorage.getItem('panel_token');if(!token){token=prompt('Panel token');if(token)sessionStorage.setItem('panel_token',token);}
fetch('/api/dashboard',{headers:{Authorization:'Bearer '+token}})
 .then(r=>r.json()).then(d=>document.getElementById('dash').textContent=JSON.stringify(d,null,2));
</script></body></html>`))
	other := "en"
	if lang == i18n.EN {
		other = "fa"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = tmpl.Execute(w, map[string]any{
		"Lang": string(lang), "Dir": lang.Dir(), "Title": title, "Sections": sections,
		"Instance": instance, "Role": role, "OtherLang": other,
	})
}

// MintToken is a small helper for the platform hub / demo wiring.
func MintToken(secret []byte, instance, role string, ttl time.Duration) string {
	return security.SignToken(secret, instance, role, ttl, time.Now())
}
