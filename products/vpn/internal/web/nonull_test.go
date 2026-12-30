package web_test

import (
	"net/http"
	"testing"

	"github.com/mrjvadi/products/kit/panelapi/panelapitest"
)

// The panel reads every list with .length and .map: a null there blanks the
// page. Each GET is walked on an empty bot and on a filled one.
func TestNoPanelEndpointSendsNullWhereTheTypeIsAList(t *testing.T) {
	r := setup(t)
	sign := func(req *http.Request) { req.Header.Set("X-Panel-Identity", r.sign(owner)) }
	gets := []string{"/api/me", "/api/status", "/api/audit", "/api/panels", "/api/locations", "/api/categories", "/api/configs",
		"/api/products", "/api/settings", "/api/admins", "/api/summary", "/api/users", "/api/services", "/api/orders", "/api/payments",
		"/api/discounts", "/api/plan-templates", "/api/sales/custom", "/api/sales/trial", "/api/sales/referral", "/api/sales/referral/totals"}
	nullable := map[string][]string{
		"/api/panels":   {"items[].health_checked_at", "items[].stock"},
		"/api/configs":  {"panels[].synced_at", "products[].category_id"},
		"/api/products": {"items[].volume_gb", "items[].category_id"},
		"/api/users":    {"next"},
		"/api/services": {"items[].expires_at", "items[].synced_at", "items[].online_at", "items[].device_limit"},
		"/api/orders":   {"next"}, "/api/discounts": {"items[].expires_at"}, "/api/sales/referral/totals": {"next"}, "/api/payments": {"next", "items[].decided_at"},
	}
	panelapitest.EveryGet(t, "empty", r.h, sign, gets, nullable)

	r.ok(owner, "POST", "/api/panels", marzban("de-1"))
	r.ok(owner, "POST", "/api/panels", map[string]any{"name": "stock", "kind": "manual", "enabled": true})
	r.ok(owner, "POST", "/api/categories", map[string]any{"title": "ماهانه", "visible": true})
	r.ok(owner, "POST", "/api/locations", map[string]any{"label": "آلمان", "visible": true, "panel_ids": []int{1}})
	r.ok(owner, "POST", "/api/locations", map[string]any{"label": "بدون پنل", "visible": true})
	r.ok(owner, "POST", "/api/products", product(map[string]any{"volume_gb": nil}))
	r.ok(owner, "POST", "/api/products", product(map[string]any{"category_id": 1, "location_ids": []int{1}}))
	r.ok(owner, "POST", "/api/discounts", map[string]any{"code": "abc", "percent": 5})
	r.addAdmin(5, adminPerms())
	panelapitest.EveryGet(t, "filled", r.h, sign, gets, nullable)
}
