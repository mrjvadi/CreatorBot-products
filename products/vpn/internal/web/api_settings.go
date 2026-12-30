package web

import (
	"net/http"
	"sort"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/settings"
)

type settingView struct {
	settings.Item
	Value string `json:"value"` // "" means the default is in use
}

func (h *Handler) settingsView(w http.ResponseWriter, r *http.Request) {
	stored, err := h.Store.Settings(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	items := settings.All()
	out := make([]settingView, 0, len(items))
	for _, it := range items {
		if settings.IsBotText(it.Key) {
			continue // edited on the texts page
		}
		it.Fa = say(w, it.Fa)
		out = append(out, settingView{it, stored[it.Key]})
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) getSettings(w http.ResponseWriter, r *http.Request) {
	if h.require(w, r, admin.Settings) {
		h.settingsView(w, r)
	}
}

// putSettings writes several values at once; all are validated first, so a bad
// one changes nothing. "" resets a key to its default.
func (h *Handler) putSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Values map[string]string `json:"values"`
	}
	if !h.require(w, r, admin.Settings) || !decode(w, r, &body) {
		return
	}
	if len(body.Values) == 0 || len(body.Values) > 16 {
		fail(w, http.StatusBadRequest, "invalid", msgInvalid)
		return
	}
	keys := make([]string, 0, len(body.Values))
	for k, v := range body.Values {
		if settings.IsSales(k) {
			badField(w, k, lang.M("web.settings.in_sales"))
			return
		}
		if settings.IsAnnouncement(k) {
			badField(w, k, lang.M("web.settings.in_announcement"))
			return
		}
		if settings.IsBotText(k) {
			badField(w, k, lang.M("web.settings.in_texts"))
			return
		}
		if err := settings.Validate(k, v); err != nil {
			badField(w, k, lang.M("web.settings.invalid"))
			return
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := h.Store.SetSetting(r.Context(), k, body.Values[k]); err != nil {
			h.storeErr(w, err)
			return
		}
	}
	h.audit(r, "settings.update", "settings", map[string]any{"keys": keys})
	h.settingsView(w, r)
}
