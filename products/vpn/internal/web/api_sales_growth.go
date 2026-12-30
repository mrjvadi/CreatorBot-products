package web

import (
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func (h *Handler) allow(p admin.Permission) func(http.ResponseWriter, *http.Request) bool {
	return func(w http.ResponseWriter, r *http.Request) bool { return h.require(w, r, p) }
}

// discountRoutes: the code routes are kit/discount's.
func (h *Handler) discountRoutes(m router) {
	discount.HTTP{
		Codes: h.Store, Allow: h.allow(admin.Catalog), Decode: decode, StoreError: h.storeErr, Conflict: store.ErrConflict,
		Fail: func(w http.ResponseWriter, status int, code, msg, field string) {
			if field != "" {
				badField(w, field, msg)
				return
			}
			fail(w, status, code, msg)
		},
		Currency: currencyRe.MatchString,
		Audit: func(r *http.Request, action string, id int, detail map[string]any) {
			h.audit(r, action, idTarget("discount", id), detail)
		},
	}.Register(m)
}

// referralRoutes: the invitation routes are kit/referral's.
func (h *Handler) referralRoutes(m router) {
	referral.HTTP{
		Report: h.Store, AllowSettings: h.allow(admin.Settings), AllowMoney: h.allow(admin.Payments),
		Decode: decode, StoreError: h.storeErr,
		Read: func(w http.ResponseWriter, r *http.Request) (referral.Settings, bool) {
			s, ok := h.salesSettings(w, r)
			return s.Referral, ok
		},
		Save: func(w http.ResponseWriter, r *http.Request, s referral.Settings) bool {
			return h.saveSales(w, r, "referral", map[string]string{
				settings.KeyReferralOn: flag(s.Enabled), settings.KeyReferralPercent: strconv.Itoa(s.Percent),
			})
		},
	}.Register(m)
}
