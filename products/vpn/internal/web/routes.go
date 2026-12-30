package web

import (
	"net/http"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
)

// router is what registering a route needs.
type router interface {
	Handle(pattern string, handler http.Handler)
	HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request))
}

// recorder registers on the mux and remembers the patterns, so a test can
// prove a rule holds for every one of them.
type recorder struct {
	mux      *http.ServeMux
	patterns *[]string
}

func (r recorder) Handle(pattern string, handler http.Handler) {
	*r.patterns = append(*r.patterns, pattern)
	r.mux.Handle(pattern, handler)
}

func (r recorder) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	r.Handle(pattern, http.HandlerFunc(handler))
}

// Routes lists every registered API pattern ("METHOD /path").
func (h *Handler) Routes() []string { return append([]string(nil), h.patterns...) }

// readOnlyGuard refuses every change by a read-only admin (or a read-only
// token), whatever the route: the rule is in one place, so a new route cannot
// forget it.
func (h *Handler) readOnlyGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead && admin.ReadOnly(adminOf(r)) {
			fail(w, http.StatusForbidden, "read_only", msgReadOnly)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) routes(m router) {
	m.HandleFunc("GET /api/me", h.me)
	m.Handle("GET /api/status", h.gated(admin.Stats, panelapi.StatusHandler(h.Status, h.Deps)))
	m.HandleFunc("GET /api/audit", h.listAudit)

	h.catalogRoutes(m)
	h.salesRoutes(m)
	h.pageRoutes(m)
	h.growthRoutes(m)
	h.featureRoutes(m)
	h.lockRoutes(m)
	h.broadcastRoutes(m)
	h.opsRoutes(m)

	h.textRoutes(m)
	h.langRoutes(m)

	m.HandleFunc("GET /api/settings", h.getSettings)
	m.HandleFunc("PUT /api/settings", h.putSettings)

	m.HandleFunc("GET /api/admins", h.listAdmins)
	m.HandleFunc("POST /api/admins", h.addAdmin)
	m.HandleFunc("PATCH /api/admins/{id}", h.patchAdmin)
	m.HandleFunc("DELETE /api/admins/{id}", h.deleteAdmin)
}

// catalogRoutes: panels, locations, categories and products.
func (h *Handler) catalogRoutes(m router) {
	m.HandleFunc("GET /api/outgoing", h.getOutgoing)
	m.HandleFunc("PUT /api/outgoing", h.putOutgoing)
	m.HandleFunc("GET /api/panels", h.listPanels)
	m.HandleFunc("POST /api/panels", h.createPanel)
	m.HandleFunc("POST /api/panels/test", h.testConnection)
	m.HandleFunc("PUT /api/panels/{id}", h.updatePanel)
	m.HandleFunc("DELETE /api/panels/{id}", h.deletePanel)
	m.HandleFunc("POST /api/panels/{id}/stock", h.importStock)

	m.HandleFunc("POST /api/panels/{id}/sync", h.syncPanel)
	h.configRoutes(m)

	m.HandleFunc("GET /api/locations", h.listLocations)
	m.HandleFunc("POST /api/locations", h.createLocation)
	m.HandleFunc("PUT /api/locations/{id}", h.updateLocation)
	m.HandleFunc("DELETE /api/locations/{id}", h.deleteLocation)
	m.HandleFunc("GET /api/categories", h.listCategories)
	m.HandleFunc("POST /api/categories", h.createCategory)
	m.HandleFunc("PUT /api/categories/{id}", h.updateCategory)
	m.HandleFunc("DELETE /api/categories/{id}", h.deleteCategory)
	m.HandleFunc("GET /api/products", h.listProducts)
	m.HandleFunc("POST /api/products", h.createProduct)
	m.HandleFunc("PUT /api/products/{id}", h.updateProduct)
	m.HandleFunc("DELETE /api/products/{id}", h.deleteProduct)

}

// configRoutes: what each panel sells, where, and the hosts of it.
func (h *Handler) configRoutes(m router) {
	m.HandleFunc("GET /api/configs", h.listConfigs)
	m.HandleFunc("POST /api/configs/update", h.updateConfigs)
	h.subRoutes(m)
	m.HandleFunc("GET /api/configs/{id}/hosts", h.listHosts)
	m.HandleFunc("POST /api/configs/{id}/hosts", h.saveHost)
	m.HandleFunc("PUT /api/configs/{id}/hosts/{host}", h.saveHost)
	m.HandleFunc("DELETE /api/configs/{id}/hosts/{host}", h.deleteHost)
	m.HandleFunc("POST /api/configs/{id}/hosts/order", h.orderHosts)
	m.HandleFunc("POST /api/configs/{id}/preview", h.previewHost)
}

// salesRoutes: customers, services, orders and payments.
func (h *Handler) salesRoutes(m router) {
	m.HandleFunc("GET /api/summary", h.summary)
	m.HandleFunc("GET /api/users", h.listUsers)
	m.HandleFunc("GET /api/users/{id}", h.getUser)
	m.HandleFunc("POST /api/users/{id}/wallet", h.adjustWallet)
	m.HandleFunc("PUT /api/users/{id}/blocked", h.setBlocked)
	m.HandleFunc("GET /api/services", h.listServices)
	m.HandleFunc("GET /api/services/export", h.exportServices)
	m.HandleFunc("POST /api/services/import", h.importServices)
	m.HandleFunc("POST /api/services/bulk", h.bulkServices)
	m.HandleFunc("GET /api/services/{id}", h.getService)
	m.HandleFunc("GET /api/services/{id}/qr", h.serviceQR)
	m.HandleFunc("POST /api/services/{id}/action", h.serviceAction)
	m.HandleFunc("POST /api/users/{id}/services", h.grantService)
	m.HandleFunc("GET /api/orders", h.listOrders)
	m.HandleFunc("GET /api/payments", h.listPayments)
	m.HandleFunc("POST /api/payments/{id}/approve", h.decidePayment(true))
	m.HandleFunc("POST /api/payments/{id}/reject", h.decidePayment(false))
	m.HandleFunc("GET /api/payments/{id}/receipt", h.receipt)

}

// pageRoutes: the public subscription page's design and links.
func (h *Handler) pageRoutes(m router) {
	m.HandleFunc("GET /api/services/{id}/page-qr", h.pageQR)
	m.HandleFunc("POST /api/services/{id}/page-token", h.rotatePageToken)
	m.HandleFunc("GET /api/subpage", h.getSubPage)
	m.HandleFunc("PUT /api/subpage", h.putSubPage)
	m.HandleFunc("PUT /api/subpage/logo", h.putLogo)
	m.HandleFunc("GET /api/subpage/logo", h.getLogo)
	m.HandleFunc("DELETE /api/subpage/logo", h.deleteLogo)
	m.HandleFunc("POST /api/subpage/preview", h.previewSubPage)
}
