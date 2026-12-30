package web

import (
	"net/http"
	"strconv"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/texts"
)

// The ad buttons of the owner's paired promo bot («ربات تبلیغات»). Pairing is
// the kit's /api/links; what is added here:
//
//	GET /api/promo/active   manage_targets or manage_texts   {enabled, max, active: [button…]}
//	PUT /api/promo/max      manage_texts   {max}: «حداکثر دکمهٔ تبلیغ», 0–10 (the setting check.ad_buttons)

type promoView struct {
	// Enabled is false when the bot runs without the bus: nothing can be pulled.
	Enabled bool                `json:"enabled"`
	Max     int                 `json:"max"`
	Active  []linkv1.PlanButton `json:"active"`
}

func (h *Handler) promoRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/promo/active", func(w http.ResponseWriter, r *http.Request) {
		if !adminOf(r).Can(admin.ManageTargets) && !h.require(w, r, admin.ManageTexts) {
			return
		}
		h.replyPromo(w, r)
	})
	m.HandleFunc("PUT /api/promo/max", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageTexts) {
			return
		}
		var body struct {
			Max int `json:"max"`
		}
		if !decode(w, r, &body) {
			return
		}
		value := strconv.Itoa(body.Max)
		if err := texts.Validate(texts.KeyAdMax, value); err != nil {
			fail(w, http.StatusBadRequest, "the number of ad buttons is 0 to 10")
			return
		}
		if err := h.Store.SetSetting(r.Context(), texts.KeyAdMax, value); err != nil {
			storeErr(w, err)
			return
		}
		h.replyPromo(w, r)
	})
}

func (h *Handler) replyPromo(w http.ResponseWriter, r *http.Request) {
	stored, err := h.Store.Settings(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	v := promoView{Max: texts.Set(stored).Int(texts.KeyAdMax), Active: []linkv1.PlanButton{}}
	if h.Ads != nil {
		v.Enabled = true
		v.Active = append(v.Active, h.Ads.Active(r.Context(), h.Now(), v.Max)...)
	}
	reply(w, http.StatusOK, v)
}
