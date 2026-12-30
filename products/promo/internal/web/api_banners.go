package web

import (
	"net/http"
	"time"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/store"
)

func (h *Handler) bannerRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/banners", h.listBanners)
	m.HandleFunc("POST /api/banners", h.createBanner)
	m.HandleFunc("GET /api/banners/{id}", h.getBanner)
	m.HandleFunc("PUT /api/banners/{id}", h.updateBanner)
	m.HandleFunc("DELETE /api/banners/{id}", h.deleteBanner)
	m.HandleFunc("POST /api/banners/{id}/from-template", h.bannerFromTemplate)
	m.HandleFunc("GET /api/campaigns", h.listCampaigns)
	m.HandleFunc("POST /api/campaigns", h.createCampaign)
	m.HandleFunc("POST /api/campaigns/from-template", h.campaignFromTemplate)
	m.HandleFunc("GET /api/campaigns/{id}", h.getCampaign)
	m.HandleFunc("PUT /api/campaigns/{id}", h.updateCampaign)
	m.HandleFunc("DELETE /api/campaigns/{id}", h.deleteCampaign)
	m.HandleFunc("POST /api/campaigns/{id}/pause", h.campaignState(banner.Pause))
	m.HandleFunc("POST /api/campaigns/{id}/resume", h.campaignState(banner.Resume))
	m.HandleFunc("POST /api/campaigns/{id}/end", h.campaignState(banner.End))
	m.HandleFunc("GET /api/timeline", h.timeline)
	m.HandleFunc("GET /api/templates", h.listTemplates)
	m.HandleFunc("POST /api/templates", h.createTemplate)
	m.HandleFunc("DELETE /api/templates/{id}", h.deleteTemplate)
	m.HandleFunc("GET /api/chats", h.listChats)
	m.HandleFunc("POST /api/chats/{id}/recheck", h.recheckChat)
	m.HandleFunc("PUT /api/chats/{id}/tags", h.setChatTags)
	m.HandleFunc("PUT /api/chats/{id}/post-buttons", h.setPostButtons)
	m.HandleFunc("GET /api/chat-tags", h.listChatTags)
	m.HandleFunc("POST /api/chat-tags", h.createChatTag)
	m.HandleFunc("PATCH /api/chat-tags/{id}", h.updateChatTag)
	m.HandleFunc("DELETE /api/chat-tags/{id}", h.deleteChatTag)
}

type replyView struct {
	Message int64 `json:"message_id"`
	Minutes int   `json:"minutes"`
}

type bannerView struct {
	ID             int32             `json:"id"`
	Name           string            `json:"name"`
	KeepAsLast     bool              `json:"keep_as_last"`
	Pin            bool              `json:"pin"`
	DeletePrevious bool              `json:"delete_previous"`
	Buttons        [][]banner.Button `json:"buttons"`
	Replies        []replyView       `json:"replies"`
	Version        int64             `json:"version"`
	CreatedAt      int64             `json:"created_at"`
	// How long it stays and how its replies are shown.
	StayFullCycle bool             `json:"stay_full_cycle"`
	LifetimeMins  int              `json:"lifetime_minutes"`
	ReplyMode     banner.ReplyMode `json:"reply_mode"`
	RepeatEvery   int              `json:"repeat_every_minutes"`
	RepeatDelete  int              `json:"repeat_delete_minutes"`
	Premium       bool             `json:"premium"`
	// PremiumEmoji says the source post has custom emoji, so the premium
	// switch has something to keep.
	PremiumEmoji bool `json:"has_custom_emoji"`
	// Content is absent for a post the bot has no record of.
	Content *contentView `json:"content,omitempty"`
}

func viewBanner(b store.Banner) bannerView {
	v := bannerView{ID: b.ID, Name: b.Name, KeepAsLast: b.KeepAsLast, Pin: b.Pin, DeletePrevious: b.DeletePrevious,
		Buttons: panelapi.List(b.Buttons), Replies: []replyView{}, Version: b.Version, CreatedAt: b.CreatedAt.UnixMilli(),
		StayFullCycle: b.Lifetime == 0, LifetimeMins: int(b.Lifetime / time.Minute), ReplyMode: b.ReplyMode,
		RepeatEvery: int(b.RepeatEvery / time.Minute), RepeatDelete: int(b.RepeatDelete / time.Minute), Premium: b.Premium,
		PremiumEmoji: hasEmoji(b), Content: viewContent(b.Content)}
	if v.ReplyMode == "" {
		v.ReplyMode = banner.Sequential
	}
	for _, r := range b.Replies {
		v.Replies = append(v.Replies, replyView{r.Message, int(r.Duration / time.Minute)})
	}
	return v
}

// bannerInput is what an editor sends. The replies are the banner's own
// messages put in the order and with the minutes wanted: the panel can reorder,
// retime and drop replies, and the bot is where new messages come from.
type bannerInput struct {
	Name           string            `json:"name"`
	KeepAsLast     bool              `json:"keep_as_last"`
	Pin            bool              `json:"pin"`
	DeletePrevious bool              `json:"delete_previous"`
	Buttons        [][]banner.Button `json:"buttons"`
	Replies        []replyView       `json:"replies"`
	Version        int64             `json:"version"`
	StayFullCycle  bool              `json:"stay_full_cycle"`
	LifetimeMins   int               `json:"lifetime_minutes"`
	ReplyMode      banner.ReplyMode  `json:"reply_mode"`
	RepeatEvery    int               `json:"repeat_every_minutes"`
	RepeatDelete   int               `json:"repeat_delete_minutes"`
	Premium        bool              `json:"premium"`
	// SourceChat and MainMessage are only read on creation.
	SourceChat  int64 `json:"source_chat_id"`
	MainMessage int64 `json:"main_message_id"`
}

func (in bannerInput) spec() banner.Spec {
	sp := banner.Spec{Name: in.Name, KeepAsLast: in.KeepAsLast, Pin: in.Pin, DeletePrevious: in.DeletePrevious, Buttons: in.Buttons,
		StayFullCycle: in.StayFullCycle, LifetimeMinutes: in.LifetimeMins, ReplyMode: in.ReplyMode, RepeatEvery: in.RepeatEvery,
		RepeatDelete: in.RepeatDelete, Premium: in.Premium}
	for _, r := range in.Replies {
		sp.Replies = append(sp.Replies, banner.ReplySpec{Message: r.Message, Minutes: r.Minutes})
	}
	return sp
}

func (h *Handler) listBanners(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Banners) {
		return
	}
	list, err := h.Store.Banners(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]bannerView, len(list))
	for i, b := range list {
		out[i] = viewBanner(b)
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) getBanner(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) {
		return
	}
	b, err := h.Store.Banner(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"banner": viewBanner(b)})
}

func (h *Handler) createBanner(w http.ResponseWriter, r *http.Request) {
	var in bannerInput
	if !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	// The content must be a message an admin of this bot sent to it.
	if _, err := h.Store.Admin(r.Context(), in.SourceChat); err != nil || in.MainMessage <= 0 || len(in.Replies) > 0 {
		panelapi.Reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "field": "main_message_id"})
		return
	}
	b, err := h.Store.CreateBanner(r.Context(), in.SourceChat, in.MainMessage, in.spec(), adminOf(r).TelegramID)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusCreated, map[string]any{"banner": viewBanner(b)})
}

func (h *Handler) updateBanner(w http.ResponseWriter, r *http.Request) {
	var in bannerInput
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) || !panelapi.Decode(w, r, &in) {
		return
	}
	cur, err := h.Store.Banner(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	if !repliesAreTheBanners(in.Replies, cur) {
		panelapi.Reply(w, http.StatusBadRequest, map[string]string{"error": "invalid", "field": "replies"})
		return
	}
	if err := h.fitsCampaigns(r.Context(), id, in.spec()); err != nil {
		h.storeErr(w, err)
		return
	}
	b, err := h.Store.UpdateBanner(r.Context(), id, in.Version, in.spec())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"banner": viewBanner(b)})
}

// repliesAreTheBanners checks that an edit only reorders, retimes or drops the
// replies the banner has: a reply message the bot never received is refused.
func repliesAreTheBanners(in []replyView, cur store.Banner) bool {
	have := map[int64]bool{}
	for _, r := range cur.Replies {
		have[r.Message] = true
	}
	for _, r := range in {
		if !have[r.Message] {
			return false
		}
	}
	return true
}

func (h *Handler) deleteBanner(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Banners) {
		return
	}
	if err := h.Store.DeleteBanner(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}
