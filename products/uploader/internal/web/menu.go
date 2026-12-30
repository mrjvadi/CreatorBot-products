package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Lane D: the menu and switches. Only keys in internal/texts that hold no
// words can be read or written; the words are the texts page's (bottexts.go).
//
//	GET    /api/menu          every switch and list with its default and override
//	PUT    /api/menu          {"values": {key: value}} validated together, saved together
//	DELETE /api/menu/{key}    back to the default
//
// Needs settings.

type textStore interface {
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
	SetSettings(ctx context.Context, kv map[string]string) error
	DeleteSettings(ctx context.Context, keys []string) error
}

func init() { registrars = append(registrars, registerMenu) }

// menuKeys are the settings this page owns: everything that is not wording.
func menuKeys() []string {
	var out []string
	for _, k := range texts.Keys() {
		if _, words := texts.BotKey(k); !words {
			out = append(out, k)
		}
	}
	return out
}

func isMenuKey(k string) bool {
	_, known := texts.Lookup(k)
	_, words := texts.BotKey(k)
	return known && !words
}

type textItemView struct {
	Key        string `json:"key"`
	Group      string `json:"group"`
	Sub        string `json:"sub,omitempty"`
	Label      string `json:"label"`
	Hint       string `json:"hint,omitempty"`
	Kind       string `json:"kind"`
	Default    string `json:"default"`
	Override   string `json:"override"`
	Overridden bool   `json:"overridden"`
	Max        int    `json:"max,omitempty"`
}

type textsView struct {
	Items []textItemView `json:"items"`
}

func registerMenu(h *Handler, mux *http.ServeMux) {
	ts, ok := storeAs[textStore](h)
	if !ok {
		return
	}
	view := func(ctx context.Context) (textsView, error) {
		cur, err := ts.SettingsByKeys(ctx, menuKeys())
		if err != nil {
			return textsView{}, err
		}
		out := textsView{Items: []textItemView{}}
		for _, it := range texts.All() {
			if !isMenuKey(it.Key) {
				continue
			}
			out.Items = append(out.Items, textItemView{Key: it.Key, Group: it.Group, Sub: it.Sub, Label: it.Label, Hint: it.Hint,
				Kind: string(it.Kind), Default: it.Default, Override: cur[it.Key], Overridden: cur[it.Key] != "", Max: it.Max})
		}
		return out, nil
	}
	mux.HandleFunc("GET /api/menu", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		v, err := view(r.Context())
		if err != nil {
			h.log.Error("read texts", "err", err)
			fail(w, http.StatusInternalServerError, "could not read")
			return
		}
		reply(w, http.StatusOK, v)
	})
	mux.HandleFunc("PUT /api/menu", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		var in struct {
			Values map[string]string `json:"values"`
		}
		if !decode(w, r, &in) {
			return
		}
		if len(in.Values) == 0 || len(in.Values) > 100 {
			fail(w, http.StatusBadRequest, "send between 1 and 100 values")
			return
		}
		for k := range in.Values {
			if !isMenuKey(k) {
				fail(w, http.StatusBadRequest, "unknown setting")
				return
			}
		}
		cur, err := ts.SettingsByKeys(r.Context(), menuKeys())
		if err != nil {
			fail(w, http.StatusInternalServerError, "could not read")
			return
		}
		clean, err := texts.ValidateChange(in.Values, func(k string) string { return cur[k] })
		if err != nil {
			status := http.StatusUnprocessableEntity
			if errors.Is(err, texts.ErrUnknownKey) {
				status = http.StatusBadRequest
			}
			fail(w, status, err.Error())
			return
		}
		if err := ts.SetSettings(r.Context(), clean); err != nil {
			h.log.Error("save texts", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		v, _ := view(r.Context())
		reply(w, http.StatusOK, v)
	})
	mux.HandleFunc("DELETE /api/menu/{key}", func(w http.ResponseWriter, r *http.Request) {
		if !h.require(w, r, admin.ManageSettings) {
			return
		}
		key := r.PathValue("key")
		if !isMenuKey(key) {
			fail(w, http.StatusNotFound, "unknown setting")
			return
		}
		if err := ts.DeleteSettings(r.Context(), []string{key}); err != nil {
			h.log.Error("reset text", "err", err)
			fail(w, http.StatusInternalServerError, "could not save")
			return
		}
		v, _ := view(r.Context())
		reply(w, http.StatusOK, v)
	})
}
