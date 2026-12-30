package web

import (
	"context"
	"net/http"
	"strings"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
)

// adView is an ad as the panel reads it. Dates are unix milliseconds, 0 for
// none; windows are in Tehran time.
type adView struct {
	ID             int32           `json:"id"`
	ChatID         int64           `json:"chat_id"`
	Title          string          `json:"title"`
	URL            string          `json:"url"`
	Label          string          `json:"label"`
	Style          ads.Style       `json:"style"`
	Mandatory      bool            `json:"mandatory"`
	Target         ads.Target      `json:"target"`
	Windows        []linkv1.Window `json:"windows"`
	StartsAt       int64           `json:"starts_at"`
	EndsAt         int64           `json:"ends_at"`
	Priority       int             `json:"priority"`
	StopAfterJoins int             `json:"stop_after_joins"`
	StopAfterViews int             `json:"stop_after_views"`
	State          ads.State       `json:"state"`
	EndedReason    ads.EndReason   `json:"ended_reason"`
	Version        int64           `json:"version"`
	Joins          int             `json:"joins"`
	ShownNow       bool            `json:"shown_now"`
	Reach          int             `json:"reach"`
}

// adInput is what an editor sends; version is required when updating.
type adInput struct {
	ChatID         int64           `json:"chat_id"`
	Title          string          `json:"title"`
	URL            string          `json:"url"`
	Label          string          `json:"label"`
	Style          ads.Style       `json:"style"`
	Mandatory      bool            `json:"mandatory"`
	Target         ads.Target      `json:"target"`
	Windows        []linkv1.Window `json:"windows"`
	StartsAt       int64           `json:"starts_at"`
	EndsAt         int64           `json:"ends_at"`
	Priority       int             `json:"priority"`
	StopAfterJoins int             `json:"stop_after_joins"`
	StopAfterViews int             `json:"stop_after_views"`
	Version        int64           `json:"version"`
}

func (in adInput) spec() (ads.Spec, error) {
	return ads.Spec{ChatID: in.ChatID, Title: in.Title, URL: in.URL, Label: in.Label, Style: in.Style, Mandatory: in.Mandatory,
		Target: in.Target, Windows: in.Windows, StartsMs: in.StartsAt, EndsMs: in.EndsAt, Priority: in.Priority,
		StopAfterJoins: in.StopAfterJoins,
		StopAfterViews: in.StopAfterViews}.Normalize()
}

func (h *Handler) viewAd(a ads.Ad, joins map[int32]int, bots []ads.Consumer) adView {
	return adView{ID: a.ID, ChatID: a.ChatID, Title: a.Title, URL: a.URL, Label: a.Label, Style: a.Style, Mandatory: a.Mandatory,
		Target: a.Target, Windows: panelapi.List(a.Windows), StartsAt: a.StartsMs, EndsAt: a.EndsMs, Priority: a.Priority,
		StopAfterJoins: a.StopAfterJoins, StopAfterViews: a.StopAfterViews, State: a.State, EndedReason: a.EndedReason, Version: a.Version,
		Joins: joins[a.ID], ShownNow: a.ShownAt(h.Now()), Reach: len(ads.Resolve(a.Target, bots))}
}

// views renders ads with their join totals and how many bots each reaches.
func (h *Handler) views(w http.ResponseWriter, r *http.Request, list []ads.Ad) ([]adView, bool) {
	joins, err := h.Store.AdJoinTotals(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return nil, false
	}
	bots, err := h.Fleet.Consumers(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return nil, false
	}
	out := make([]adView, 0, len(list))
	for _, a := range list {
		out = append(out, h.viewAd(a, joins, bots))
	}
	return out, true
}

func (h *Handler) one(w http.ResponseWriter, r *http.Request, code int, a ads.Ad) {
	vs, ok := h.views(w, r, []ads.Ad{a})
	if !ok {
		return
	}
	h.OnChange()
	panelapi.Reply(w, code, map[string]any{"ad": vs[0], "effective_within_seconds": ads.PlanDelaySeconds})
}

func (h *Handler) listAds(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Ads) {
		return
	}
	var states []ads.State
	if s := r.URL.Query().Get("state"); s != "" {
		states = []ads.State{ads.State(s)}
	}
	list, err := h.Store.Ads(r.Context(), states...)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if vs, ok := h.views(w, r, list); ok {
		panelapi.Reply(w, http.StatusOK, map[string]any{"items": vs})
	}
}

func (h *Handler) getAd(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Ads) {
		return
	}
	a, err := h.Store.Ad(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	vs, ok := h.views(w, r, []ads.Ad{a})
	if ok {
		panelapi.Reply(w, http.StatusOK, map[string]any{"ad": vs[0]})
	}
}

func adID(w http.ResponseWriter, r *http.Request) (int32, bool) {
	n, ok := panelapi.PathID(w, r)
	if ok && (n < 1 || n > 1<<31-1) {
		panelapi.Fail(w, http.StatusBadRequest, "bad id")
		return 0, false
	}
	return int32(n), ok
}

// defaultLabel writes the button's words in the bot's language when the editor
// gave none.
func (h *Handler) defaultLabel(ctx context.Context, in *adInput) {
	title := strings.TrimSpace(in.Title)
	if strings.TrimSpace(in.Label) == "" && title != "" {
		p := h.Lang.Bundle.Printer(h.Lang.Code(ctx))
		in.Label = ads.ClipLabel(p.T("link.default_label", kitlang.V{"title": title}))
	}
}

func (h *Handler) createAd(w http.ResponseWriter, r *http.Request) {
	var in adInput
	if !h.require(w, r, admin.Ads) || !panelapi.Decode(w, r, &in) {
		return
	}
	h.defaultLabel(r.Context(), &in)
	spec, err := in.spec()
	if err != nil {
		h.storeErr(w, err)
		return
	}
	a, err := h.Store.CreateAd(r.Context(), spec, adminOf(r).TelegramID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.one(w, r, http.StatusCreated, a)
}

func (h *Handler) updateAd(w http.ResponseWriter, r *http.Request) {
	var in adInput
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Ads) || !panelapi.Decode(w, r, &in) {
		return
	}
	h.defaultLabel(r.Context(), &in)
	spec, err := in.spec()
	if err != nil {
		h.storeErr(w, err)
		return
	}
	a, err := h.Store.UpdateAd(r.Context(), id, in.Version, spec)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.one(w, r, http.StatusOK, a)
}

func (h *Handler) deleteAd(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Ads) {
		return
	}
	if err := h.Store.DeleteAd(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// stateChange is pause, resume or end. The editor sends the version it saw;
// the buttons leave or join the bots at their next pull, within a minute (B6).
func (h *Handler) stateChange(act ads.Action) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Version int64 `json:"version"`
		}
		id, ok := adID(w, r)
		if !ok || !h.require(w, r, admin.Ads) || !panelapi.Decode(w, r, &body) {
			return
		}
		a, err := h.Store.ChangeState(r.Context(), id, body.Version, act, h.Now().UnixMilli())
		if err != nil {
			h.storeErr(w, err)
			return
		}
		h.one(w, r, http.StatusOK, a)
	}
}

func (h *Handler) channels(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Ads) {
		return
	}
	l, err := h.Members.Channels(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, l)
}
