package web

import (
	"net/http"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/store"
)

type botView struct {
	Address string `json:"address"`
	Product string `json:"product"`
	// Username is the bot's @name without the @.
	Username string  `json:"username"`
	Label    string  `json:"label"`
	Tags     []int32 `json:"tags"`
	// LastPullAt is when the bot last asked this bot for its plan (the link's
	// last verified exchange).
	LastPullAt *time.Time `json:"last_pull_at"`
	LastError  string     `json:"last_error"`
	// ActiveAds is how many running ads reach it.
	ActiveAds int `json:"active_ads"`
}

func (h *Handler) listBots(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Bots) {
		return
	}
	bots, err := h.Fleet.Bots(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	running, err := h.Store.Ads(r.Context(), ads.Active)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]botView, 0, len(bots))
	for _, b := range bots {
		v := botView{Address: b.Pair.Address, Product: b.Pair.Product, Username: b.Pair.Username, Label: b.Pair.Label,
			Tags: panelapi.List(b.Tags), LastPullAt: b.Pair.LastSeenAt, LastError: b.Pair.LastError}
		for _, a := range running {
			if a.Target.Reaches(b.Consumer()) {
				v.ActiveAds++
			}
		}
		out = append(out, v)
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) setBotTags(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Tags []int32 `json:"tags"`
	}
	if !h.require(w, r, admin.Bots) || !panelapi.Decode(w, r, &body) {
		return
	}
	_, found, err := h.Fleet.Find(r.Context(), r.PathValue("address"))
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if !found {
		panelapi.Fail(w, http.StatusNotFound, "not_found")
		return
	}
	if err := h.Store.SetBotTags(r.Context(), r.PathValue("address"), uniqueTags(body.Tags)); err != nil {
		h.storeErr(w, err)
		return
	}
	h.OnChange()
	panelapi.Reply(w, http.StatusOK, map[string]any{"tags": uniqueTags(body.Tags), "effective_within_seconds": ads.PlanDelaySeconds})
}

func uniqueTags(in []int32) []int32 {
	seen := map[int32]bool{}
	out := []int32{}
	for _, t := range in {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

type tagView struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

func (h *Handler) listTags(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Bots) {
		return
	}
	ts, err := h.Store.Tags(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": tagViews(ts)})
}

func tagViews(ts []store.Tag) []tagView {
	out := make([]tagView, 0, len(ts))
	for _, t := range ts {
		out = append(out, tagView{t.ID, t.Name})
	}
	return out
}

func (h *Handler) createTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !h.require(w, r, admin.Bots) || !panelapi.Decode(w, r, &body) {
		return
	}
	t, err := h.Store.CreateTag(r.Context(), body.Name)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusCreated, tagView{t.ID, t.Name})
}

func (h *Handler) renameTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Bots) || !panelapi.Decode(w, r, &body) {
		return
	}
	t, err := h.Store.RenameTag(r.Context(), id, body.Name)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, tagView{t.ID, t.Name})
}

func (h *Handler) deleteTag(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Bots) {
		return
	}
	if err := h.Store.DeleteTag(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	h.OnChange()
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}
