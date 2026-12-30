package web

import (
	"net/http"
	"strconv"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/viewad"
)

// The ad buttons of the paired promo bot («ربات تبلیغات»). Pairing is the
// kit's /api/links; what is added here:
//
//	GET /api/promo/active   settings or codes   {enabled, max, active: [button…]}
//	PUT /api/promo/max      settings            {max}: «حداکثر دکمهٔ تبلیغ», 0–10
//	PUT /api/promo/view-cooldown settings       {minutes}: «فاصلهٔ نمایش بنر», 0–1440

// ExtPromo is the host's promo.Source; absent when the bot has no bus.
const ExtPromo = "promo.ads"

type promoView struct {
	// Enabled is false when the bot runs without the bus: nothing can be pulled.
	Enabled bool `json:"enabled"`
	Max     int  `json:"max"`
	// ViewCooldownMin is the minutes a user waits between two banner ads.
	ViewCooldownMin int                 `json:"view_cooldown_min"`
	Active          []linkv1.PlanButton `json:"active"`
}

func init() { registrars = append(registrars, registerPromo) }

func registerPromo(h *Handler, mux *http.ServeMux) {
	mux.HandleFunc("GET /api/promo/active", func(w http.ResponseWriter, r *http.Request) {
		if h.requireAny(w, r, admin.ManageSettings, admin.ManageCodes) {
			reply(w, http.StatusOK, h.promoView(r))
		}
	})
	mux.HandleFunc("PUT /api/promo/max", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var body struct {
			Max int `json:"max"`
		}
		if !decode(w, r, &body) {
			return
		}
		if !promoplan.ValidMax(body.Max) {
			fail(w, http.StatusBadRequest, "the number of ad buttons is 0 to "+strconv.Itoa(promoplan.MaxCap))
			return
		}
		if err := h.store.SetSetting(r.Context(), promoplan.SettingMax, strconv.Itoa(body.Max)); err != nil {
			h.log.Error("save ad button cap", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		reply(w, http.StatusOK, h.promoView(r))
	})
	mux.HandleFunc("PUT /api/promo/view-cooldown", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var body struct {
			Minutes int `json:"minutes"`
		}
		if !decode(w, r, &body) {
			return
		}
		if !viewad.ValidCooldownMinutes(body.Minutes) {
			fail(w, http.StatusBadRequest, "the banner cooldown is 0 to "+strconv.Itoa(viewad.MaxCooldownMinutes)+" minutes")
			return
		}
		if err := h.store.SetSetting(r.Context(), viewad.SettingCooldown, strconv.Itoa(body.Minutes)); err != nil {
			h.log.Error("save banner cooldown", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		reply(w, http.StatusOK, h.promoView(r))
	})
}

// promoView is the cap and the buttons the bot shows right now. The cap read
// back from the store is the one the bot uses (promoplan.ClampMax).
func (h *Handler) promoView(r *http.Request) promoView {
	raw, _ := h.store.Setting(r.Context(), promoplan.SettingMax)
	cd, _ := h.store.Setting(r.Context(), viewad.SettingCooldown)
	v := promoView{Max: promoplan.ClampMax(raw), ViewCooldownMin: int(viewad.ParseCooldown(cd) / time.Minute), Active: []linkv1.PlanButton{}}
	if src, ok := ext[promoplan.Source](h, ExtPromo); ok {
		v.Enabled = true
		v.Active = append(v.Active, src.Active(r.Context(), h.now(), v.Max)...)
	}
	return v
}
