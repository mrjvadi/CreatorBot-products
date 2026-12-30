package web

import (
	"net/http"
	"sort"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/settings"
)

type settingView struct {
	Key     string `json:"key"`
	Fa      string `json:"fa"`
	Default bool   `json:"default"`
	Value   string `json:"value"` // "" means the default is in use
	On      bool   `json:"on"`
}

func (h *Handler) settingsView(w http.ResponseWriter, r *http.Request) {
	stored, err := h.Store.Settings(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	set := settings.Set(stored)
	items := settings.All()
	out := make([]settingView, 0, len(items))
	for _, it := range items {
		out = append(out, settingView{it.Key, it.Fa, it.Default, stored[it.Key], set.On(it.Key)})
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
	if !h.require(w, r, admin.Settings) || !panelapi.Decode(w, r, &body) {
		return
	}
	if len(body.Values) == 0 || len(body.Values) > 16 {
		panelapi.Fail(w, http.StatusBadRequest, "invalid")
		return
	}
	keys := make([]string, 0, len(body.Values))
	for k, v := range body.Values {
		if err := settings.Validate(k, v); err != nil {
			panelapi.Reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "key": k})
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
	h.settingsView(w, r)
}
