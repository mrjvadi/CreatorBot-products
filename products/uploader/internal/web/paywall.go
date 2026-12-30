package web

import (
	"net/http"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// registerPaywall sets which plan a code needs.
func registerPaywall(h *Handler, mux *http.ServeMux, ps payWebStore) {
	mux.HandleFunc("PUT /api/codes/{slug}/paywall", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		c, ok := h.loadCode(w, r)
		if !ok {
			return
		}
		var in struct {
			Entitlement string `json:"entitlement"`
		}
		if !decode(w, r, &in) || !h.entitlementOK(w, r, ps, in.Entitlement) {
			return
		}
		if err := ps.SetEntitlement(r.Context(), string(c.ID), in.Entitlement); err != nil {
			h.payError(w, "set paywall", err)
			return
		}
		c.Gates.Entitlement = in.Entitlement
		reply(w, http.StatusOK, h.detail(r.Context(), c))
	})
	mux.HandleFunc("PUT /api/paywall", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageCodes) {
			return
		}
		var in struct {
			Entitlement string `json:"entitlement"`
		}
		if !decode(w, r, &in) || !h.entitlementOK(w, r, ps, in.Entitlement) {
			return
		}
		n, err := ps.SetAllEntitlements(r.Context(), in.Entitlement)
		if err != nil {
			h.payError(w, "set paywall", err)
			return
		}
		reply(w, http.StatusOK, map[string]int{"changed": n})
	})
}

// entitlementOK validates "", "any" or "plan:<id>" and that the plan exists.
func (h *Handler) entitlementOK(w http.ResponseWriter, r *http.Request, ps payWebStore, s string) bool {
	e, ok, err := pay.ParseEntitlement(s)
	if err != nil {
		fail(w, http.StatusBadRequest, "Check the values: the paywall is off, any plan, or one plan")
		return false
	}
	if ok && !e.Any {
		if _, err := ps.Plan(r.Context(), e.PlanID); err != nil {
			fail(w, http.StatusBadRequest, "Check the values: no such plan")
			return false
		}
	}
	return true
}
