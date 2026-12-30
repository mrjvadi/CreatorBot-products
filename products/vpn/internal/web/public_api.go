package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/ratelimit"
	"github.com/mrjvadi/products/vpn/internal/apitoken"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// apiPrefix is where tokens reach the API on the public address.
const apiPrefix = "/api/v1"

// Limits of the public API: per address before anything is looked up, per
// address for tokens that are wrong, and per token.
const (
	ipRate, ipBurst       = 20, 60
	badRate, badBurst     = 0.1, 10
	tokenRate, tokenBurst = 5, 30
	limiterKeys           = 20000
)

type tokenKey struct{}

// endpoint is one route tokens may use. This list is the whole public API, and
// the guide page is drawn from it: a route that is not here (admins, tokens,
// backup, settings, panel changes) cannot be reached with a token.
type endpoint struct {
	method, path string
	perm         string // the scope it needs, "" for any
	fa, en       string
	example      string // request body, "" for none
	handler      http.HandlerFunc
}

func (h *Handler) endpoints() []endpoint {
	return []endpoint{
		{"GET", "/summary", "stats", lang.M("web.api.stats"), "Sales and service numbers", "", h.summary},
		{"GET", "/users", "users", lang.M("web.api.users"), "Customers (q, before)", "", h.listUsers},
		{"GET", "/users/{id}", "users", lang.M("web.api.user"), "One customer", "", h.getUser},
		{"PUT", "/users/{id}/blocked", "users", lang.M("web.api.block"), "Block or unblock a customer", `{"blocked": true}`, h.setBlocked},
		{"POST", "/users/{id}/wallet", "payments", lang.M("web.api.wallet"), "Change a wallet", lang.M("web.api.wallet_example"), h.adjustWallet},
		{"POST", "/users/{id}/services", "users", lang.M("web.api.grant"), "Give a service without a sale", `{"product_id": 1, "location_id": 1, "key": "order-1234-abcd"}`, h.grantService},
		{"GET", "/services", "users", lang.M("web.api.services"), "Services (state, q, page, per)", "", h.listServices},
		{"GET", "/services/{id}", "users", lang.M("web.api.service"), "One service", "", h.getService},
		{"POST", "/services/{id}/action", "users", lang.M("web.api.action"), "Act on a service", `{"type": "add_gb", "gb": 10, "key": "order-1234-abcd"}`, h.serviceAction},
		{"GET", "/orders", "payments", lang.M("web.api.orders"), "Orders", "", h.listOrders},
		{"GET", "/payments", "payments", lang.M("web.api.payments"), "Payments", "", h.listPayments},
		{"GET", "/products", "catalog", lang.M("web.api.products"), "Products", "", h.listProducts},
		{"GET", "/locations", "catalog", lang.M("web.api.locations"), "Locations", "", h.listLocations},
		{"GET", "/categories", "catalog", lang.M("web.api.categories"), "Categories", "", h.listCategories},
		{"GET", "/panels", "panels", lang.M("web.api.panels"), "Panels (never credentials)", "", h.listPanels},
		{"GET", "/monitor", "stats", lang.M("web.api.panel_status"), "Live status of the panels", "", h.monitorStatus},
	}
}

type endpointView struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Perm    string `json:"perm"`
	Fa      string `json:"fa"`
	En      string `json:"en"`
	Example string `json:"example"`
}

func (h *Handler) endpointViews(code string) []endpointView {
	out := []endpointView{}
	for _, e := range h.endpoints() {
		out = append(out, endpointView{e.method, e.path, e.perm, lang.Say(code, e.fa), e.en, lang.Say(code, e.example)})
	}
	return out
}

type publicAPI struct {
	h              *Handler
	mux            *http.ServeMux
	ips, bad, each *ratelimit.Limiter
}

// PublicAPI serves /api/v1 to API tokens. It is the only part of this handler
// meant for the internet; the panel's own routes stay behind the hub.
func (h *Handler) PublicAPI() http.Handler {
	a := &publicAPI{h: h, mux: http.NewServeMux(),
		ips:  ratelimit.New(ipRate, ipBurst, limiterKeys, h.Now),
		bad:  ratelimit.New(badRate, badBurst, limiterKeys, h.Now),
		each: ratelimit.New(tokenRate, tokenBurst, limiterKeys, h.Now)}
	for _, e := range h.endpoints() {
		a.mux.Handle(e.method+" "+apiPrefix+e.path, h.readOnlyGuard(e.handler))
	}
	return inPanelLang(a)
}

func (a *publicAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	ip := ratelimit.ClientIP(r)
	if !a.ips.Allow(ip) {
		tooMany(w)
		return
	}
	t, ok := a.authenticate(w, r, ip)
	if !ok {
		return
	}
	if !a.each.Allow(t.Prefix) {
		tooMany(w)
		return
	}
	creator, err := a.h.Store.Admin(r.Context(), t.CreatedBy)
	if err != nil { // the creator is no longer an admin
		a.refuse(w, ip, err)
		return
	}
	if _, pattern := a.mux.Handler(r); pattern == "" {
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
		return
	}
	r = panelapi.With(r.WithContext(context.WithValue(r.Context(), tokenKey{}, t.ID)), apitoken.Act(creator, t.Perms, t.ReadOnly))
	a.mux.ServeHTTP(w, r)
}

func (a *publicAPI) authenticate(w http.ResponseWriter, r *http.Request, ip string) (store.APIToken, bool) {
	plain, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer || !apitoken.WellFormed(plain) {
		a.refuse(w, ip, store.ErrNotFound)
		return store.APIToken{}, false
	}
	t, err := a.h.Store.UseAPIToken(r.Context(), apitoken.Hash(plain), a.h.Now())
	if err != nil {
		a.refuse(w, ip, err)
		return store.APIToken{}, false
	}
	return t, true
}

// refuse answers one and the same 401 for every bad token, slower for an
// address that keeps trying; a database failure is a 503, not «wrong token».
func (a *publicAPI) refuse(w http.ResponseWriter, ip string, err error) {
	if !errors.Is(err, store.ErrNotFound) {
		a.h.Log.Warn("api: token check failed", "err", err)
		fail(w, http.StatusServiceUnavailable, "unavailable", lang.M("web.api.unavailable"))
		return
	}
	if !a.bad.Allow(ip) {
		tooMany(w)
		return
	}
	w.Header().Set("WWW-Authenticate", "Bearer")
	fail(w, http.StatusUnauthorized, "bad_token", lang.M("web.api.bad_token"))
}

func tooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "10")
	fail(w, http.StatusTooManyRequests, "rate_limited", lang.M("web.api.rate_limited"))
}
