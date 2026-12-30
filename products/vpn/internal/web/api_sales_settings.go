package web

import (
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/settings"
)

type customBody struct {
	Enabled  bool  `json:"enabled"`
	GBPrice  int64 `json:"gb_price_minor"`
	DayPrice int64 `json:"day_price_minor"`
	GBMin    int   `json:"gb_min"`
	GBMax    int   `json:"gb_max"`
	DaysMin  int   `json:"days_min"`
	DaysMax  int   `json:"days_max"`
}

type trialBody struct {
	Enabled    bool `json:"enabled"`
	MB         int  `json:"mb"`
	Hours      int  `json:"hours"`
	PerUser    int  `json:"per_user"`
	LocationID int  `json:"location_id"`
}

// salesSettings reads the stored sales settings for an admin who may change them.
func (h *Handler) salesSettings(w http.ResponseWriter, r *http.Request) (settings.Sales, bool) {
	if !h.require(w, r, admin.Settings) {
		return settings.Sales{}, false
	}
	stored, err := h.Store.Settings(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return settings.Sales{}, false
	}
	return settings.ParseSales(stored), true
}

// saveSales validates every value, writes them together, audits once and
// reports the field that was refused.
func (h *Handler) saveSales(w http.ResponseWriter, r *http.Request, what string, values map[string]string) bool {
	for key, value := range values {
		if settings.Validate(key, value) != nil {
			badField(w, key, lang.M("web.settings.invalid"))
			return false
		}
	}
	if err := h.Store.SetSettings(r.Context(), values); err != nil {
		h.storeErr(w, err)
		return false
	}
	detail := map[string]any{}
	for k, v := range values {
		detail[k] = v
	}
	h.audit(r, "settings."+what, "settings", detail)
	return true
}

func flag(on bool) string {
	if on {
		return "1"
	}
	return "0"
}

func replyCustom(w http.ResponseWriter, c settings.Custom) {
	panelapi.Reply(w, http.StatusOK, struct {
		customBody
		Active bool `json:"active"`
	}{customBody{c.Enabled, c.GBPrice, c.DayPrice, c.GBMin, c.GBMax, c.DaysMin, c.DaysMax}, c.Active()})
}

func (h *Handler) getCustom(w http.ResponseWriter, r *http.Request) {
	if s, ok := h.salesSettings(w, r); ok {
		replyCustom(w, s.Custom)
	}
}

func (h *Handler) putCustom(w http.ResponseWriter, r *http.Request) {
	var b customBody
	if !h.require(w, r, admin.Settings) || !decode(w, r, &b) {
		return
	}
	switch {
	case b.GBMin > b.GBMax:
		badField(w, settings.KeyCustomGBMax, lang.M("web.sales.volume_bounds"))
		return
	case b.DaysMin > b.DaysMax:
		badField(w, settings.KeyCustomDaysMax, lang.M("web.sales.days_bounds"))
		return
	}
	n := strconv.Itoa
	if h.saveSales(w, r, "custom", map[string]string{
		settings.KeyCustomOn:      flag(b.Enabled),
		settings.KeyCustomGBPrice: strconv.FormatInt(b.GBPrice, 10), settings.KeyCustomDayPrice: strconv.FormatInt(b.DayPrice, 10),
		settings.KeyCustomGBMin: n(b.GBMin), settings.KeyCustomGBMax: n(b.GBMax),
		settings.KeyCustomDaysMin: n(b.DaysMin), settings.KeyCustomDaysMax: n(b.DaysMax),
	}) {
		h.getCustom(w, r)
	}
}

func replyTrial(w http.ResponseWriter, t settings.Trial) {
	panelapi.Reply(w, http.StatusOK, struct {
		trialBody
		Active bool `json:"active"`
	}{trialBody{t.Enabled, t.MB, t.Hours, t.PerUser, t.LocationID}, t.Active()})
}

func (h *Handler) getTrial(w http.ResponseWriter, r *http.Request) {
	if s, ok := h.salesSettings(w, r); ok {
		replyTrial(w, s.Trial)
	}
}

func (h *Handler) putTrial(w http.ResponseWriter, r *http.Request) {
	var b trialBody
	if !h.require(w, r, admin.Settings) || !decode(w, r, &b) {
		return
	}
	if b.Enabled && (b.MB <= 0 || b.Hours <= 0) {
		badField(w, settings.KeyTrialMB, lang.M("web.sales.trial_values"))
		return
	}
	if b.LocationID != 0 {
		if _, err := h.Store.Location(r.Context(), b.LocationID); err != nil {
			h.storeErr(w, err)
			return
		}
	}
	n := strconv.Itoa
	if h.saveSales(w, r, "trial", map[string]string{
		settings.KeyTrialOn: flag(b.Enabled), settings.KeyTrialMB: n(b.MB), settings.KeyTrialHours: n(b.Hours),
		settings.KeyTrialPerUser: n(b.PerUser), settings.KeyTrialLocation: n(b.LocationID),
	}) {
		h.getTrial(w, r)
	}
}
