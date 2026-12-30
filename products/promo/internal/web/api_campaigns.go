package web

import (
	"net/http"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/settings"
	"github.com/mrjvadi/products/promo/internal/store"
)

type campaignView struct {
	ID              int32           `json:"id"`
	Name            string          `json:"name"`
	Windows         []linkv1.Window `json:"windows"`
	IntervalMinutes int             `json:"interval_minutes"`
	Order           banner.Order    `json:"order"`
	RotationMinutes int             `json:"rotation_minutes"`
	DeleteAfterMins int             `json:"delete_after_minutes"`
	EndAt           int64           `json:"end_at"`   // unix ms, 0 = none
	StartAt         int64           `json:"start_at"` // unix ms, 0 = at once
	MaxSends        int             `json:"max_sends"`
	MinMembers      int             `json:"min_member_count"`
	State           banner.State    `json:"state"`
	EndedReason     string          `json:"ended_reason"`
	Banners         []int32         `json:"banners"`
	Tags            []int32         `json:"tags"`
	Chats           []int64         `json:"chats"`
	Version         int64           `json:"version"`
	// Refusal is why the planner does not plan this running campaign: its
	// repeats would take more of Telegram's rate than the bot may spend.
	Refusal string `json:"refusal,omitempty"`
}

func (h *Handler) viewCampaign(c store.Campaign) campaignView {
	v := viewCampaign(c)
	if h.Refused != nil && c.State == banner.Running {
		v.Refusal = h.Refused.Why(c.ID)
	}
	return v
}

func viewCampaign(c store.Campaign) campaignView {
	v := campaignView{ID: c.ID, Name: c.Name, Windows: c.Windows, IntervalMinutes: int(c.Interval / time.Minute), Order: c.Order,
		RotationMinutes: int(c.Rotation / time.Minute), DeleteAfterMins: int(c.DeleteAfter / time.Minute), MinMembers: c.MinMembers,
		State: c.State, EndedReason: string(c.EndedReason), Banners: panelapi.List(c.BannerIDs), Tags: panelapi.List(c.Tags), Chats: panelapi.List(c.Chats), Version: c.Version}
	v.Windows = panelapi.List(v.Windows)
	if !c.EndAt.IsZero() {
		v.EndAt = c.EndAt.UnixMilli()
	}
	if !c.StartAt.IsZero() {
		v.StartAt = c.StartAt.UnixMilli()
	}
	v.MaxSends = c.MaxSends
	if c.CountReached {
		v.EndedReason = "count"
	}
	return v
}

// campaignInput is what an editor sends. Absent windows (not an empty list)
// mean the default window of the settings; an empty list means all day.
type campaignInput struct {
	Name            string          `json:"name"`
	Windows         []linkv1.Window `json:"windows"`
	IntervalMinutes int             `json:"interval_minutes"`
	Order           banner.Order    `json:"order"`
	RotationMinutes int             `json:"rotation_minutes"`
	DeleteAfterMins int             `json:"delete_after_minutes"`
	EndAt           int64           `json:"end_at"`
	StartAt         int64           `json:"start_at"`
	MaxSends        int             `json:"max_sends"`
	MinMembers      int             `json:"min_member_count"`
	Banners         []int32         `json:"banners"`
	Tags            []int32         `json:"tags"`
	Chats           []int64         `json:"chats"`
	Version         int64           `json:"version"`
}

func (in campaignInput) spec() banner.CampaignSpec {
	sp := banner.CampaignSpec{Name: in.Name, Windows: in.Windows, IntervalMinutes: in.IntervalMinutes, Order: in.Order,
		RotationMinutes: in.RotationMinutes, DeleteAfterMins: in.DeleteAfterMins, MinMembers: in.MinMembers,
		Banners: in.Banners, Tags: in.Tags, Chats: in.Chats, MaxSends: in.MaxSends}
	if in.StartAt > 0 {
		sp.StartAt = time.UnixMilli(in.StartAt)
	}
	if in.EndAt > 0 {
		sp.EndAt = time.UnixMilli(in.EndAt)
	}
	return sp
}

// withDefaultWindow fills absent windows from the settings.
func (h *Handler) withDefaultWindow(r *http.Request, sp banner.CampaignSpec) banner.CampaignSpec {
	if sp.Windows != nil {
		return sp
	}
	vals, err := h.Store.Settings(r.Context())
	if err != nil {
		return sp // all day; the editor sees it and can change it
	}
	from, to := settings.Set(vals).DefaultWindow()
	sp.Windows = []linkv1.Window{{Days: 0x7f, From: from, To: to}}
	return sp
}

func (h *Handler) listCampaigns(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Banners) {
		return
	}
	var states []banner.State
	if s := r.URL.Query().Get("state"); s != "" {
		states = []banner.State{banner.State(s)}
	}
	list, err := h.Store.Campaigns(r.Context(), states...)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]campaignView, len(list))
	for i, c := range list {
		out[i] = h.viewCampaign(c)
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) getCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) {
		return
	}
	c, err := h.Store.Campaign(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"campaign": h.viewCampaign(c)})
}

func (h *Handler) createCampaign(w http.ResponseWriter, r *http.Request) {
	var in campaignInput
	if !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	h.makeCampaign(w, r, h.withDefaultWindow(r, in.spec()))
}

func (h *Handler) makeCampaign(w http.ResponseWriter, r *http.Request, sp banner.CampaignSpec) {
	if err := h.fitsBanners(r.Context(), sp); err != nil {
		h.storeErr(w, err)
		return
	}
	c, err := h.Store.CreateCampaign(r.Context(), sp, adminOf(r).TelegramID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.OnChange()
	panelapi.Reply(w, http.StatusCreated, map[string]any{"campaign": h.viewCampaign(c)})
}

func (h *Handler) updateCampaign(w http.ResponseWriter, r *http.Request) {
	var in campaignInput
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	sp := h.withDefaultWindow(r, in.spec())
	if err := h.fitsBanners(r.Context(), sp); err != nil {
		h.storeErr(w, err)
		return
	}
	c, err := h.Store.UpdateCampaign(r.Context(), id, in.Version, sp)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.OnChange()
	panelapi.Reply(w, http.StatusOK, map[string]any{"campaign": h.viewCampaign(c)})
}

func (h *Handler) deleteCampaign(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) {
		return
	}
	if err := h.Store.DeleteCampaign(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// campaignState is pause, resume or end; the editor sends the version it saw.
func (h *Handler) campaignState(act banner.Action) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Version int64 `json:"version"`
		}
		id, ok := adID(w, r)
		if !ok || !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &body) {
			return
		}
		c, err := h.Store.ChangeCampaignState(r.Context(), id, body.Version, act)
		if err != nil {
			h.storeErr(w, err)
			return
		}
		h.OnChange()
		panelapi.Reply(w, http.StatusOK, map[string]any{"campaign": h.viewCampaign(c)})
	}
}
