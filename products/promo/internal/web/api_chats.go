package web

import (
	"net/http"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/store"
)

type chatView struct {
	ChatID      int64    `json:"chat_id"`
	Title       string   `json:"title"`
	Username    string   `json:"username"`
	OK          bool     `json:"ok"`
	Reason      string   `json:"reason"`
	Missing     []string `json:"missing"`
	MemberCount int      `json:"member_count"`
	Tags        []int32  `json:"tags"`
	Rights      struct {
		Post   bool `json:"post"`
		Edit   bool `json:"edit"`
		Delete bool `json:"delete"`
	} `json:"rights"`
	PostButtons struct {
		Enabled bool              `json:"enabled"`
		Rows    [][]banner.Button `json:"rows"`
	} `json:"post_buttons"`
}

func (h *Handler) viewChat(r *http.Request, c store.Channel) (chatView, error) {
	v := chatView{ChatID: c.ChatID, Title: c.Title, Username: c.Username, Reason: c.Reason, Missing: panelapi.List(c.Missing()), MemberCount: c.MemberCount, Tags: panelapi.List(c.Tags)}
	v.OK = c.OK() && len(v.Missing) == 0
	v.Rights.Post, v.Rights.Edit, v.Rights.Delete = c.Rights.PostMessages, c.Rights.EditMessages, c.Rights.DeleteMessage
	pb, err := h.Store.PostButtons(r.Context(), c.ChatID)
	v.PostButtons.Enabled, v.PostButtons.Rows = pb.Enabled, panelapi.List(pb.Rows)
	return v, err
}

func (h *Handler) listChats(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Channels) {
		return
	}
	list, err := h.Store.Channels(r.Context())
	out := make([]chatView, 0, len(list))
	for _, c := range list {
		if err != nil {
			break
		}
		var v chatView
		if v, err = h.viewChat(r, c); err == nil {
			out = append(out, v)
		}
	}
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) chatReply(w http.ResponseWriter, r *http.Request, chat int64) {
	c, err := h.Store.Channel(r.Context(), chat)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	v, err := h.viewChat(r, c)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"chat": v})
}

func (h *Handler) recheckChat(w http.ResponseWriter, r *http.Request) {
	chat, ok := panelapi.PathID(w, r)
	if !ok || !h.require(w, r, admin.Channels) {
		return
	}
	if h.Recheck == nil {
		panelapi.Fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	if _, err := h.Recheck.Recheck(r.Context(), chat); err != nil {
		h.Log.Info("rechecking a channel", "chat", chat, "err", err)
		if _, cerr := h.Store.Channel(r.Context(), chat); cerr != nil {
			h.storeErr(w, cerr)
			return
		}
		panelapi.Fail(w, http.StatusBadGateway, "telegram")
		return
	}
	h.chatReply(w, r, chat)
}

func (h *Handler) setChatTags(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Tags []int32 `json:"tags"`
	}
	chat, ok := panelapi.PathID(w, r)
	if !ok || !h.require(w, r, admin.Channels) || !panelapi.Decode(w, r, &in) {
		return
	}
	if _, err := h.Store.Channel(r.Context(), chat); err != nil {
		h.storeErr(w, err)
		return
	}
	if err := h.Store.SetChannelTags(r.Context(), chat, in.Tags); err != nil {
		h.storeErr(w, err)
		return
	}
	h.chatReply(w, r, chat)
}

func (h *Handler) setPostButtons(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool              `json:"enabled"`
		Rows    [][]banner.Button `json:"rows"`
	}
	chat, ok := panelapi.PathID(w, r)
	if !ok || !h.require(w, r, admin.Channels) || !panelapi.Decode(w, r, &in) {
		return
	}
	if _, err := h.Store.Channel(r.Context(), chat); err != nil {
		h.storeErr(w, err)
		return
	}
	if err := h.Store.SetPostButtons(r.Context(), chat, store.PostButtons{Enabled: in.Enabled, Rows: in.Rows}); err != nil {
		h.storeErr(w, err)
		return
	}
	h.chatReply(w, r, chat)
}

type chatTagView struct {
	ID     int32  `json:"id"`
	Name   string `json:"name"`
	Parent int32  `json:"parent_id"`
}

func (h *Handler) listChatTags(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Channels) {
		return
	}
	ts, err := h.Store.ChannelTags(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]chatTagView, len(ts))
	for i, t := range ts {
		out[i] = chatTagView{t.ID, t.Name, t.Parent}
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) createChatTag(w http.ResponseWriter, r *http.Request) {
	var in chatTagView
	if !h.require(w, r, admin.Channels) || !panelapi.Decode(w, r, &in) {
		return
	}
	t, err := h.Store.CreateChannelTag(r.Context(), in.Name, in.Parent)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusCreated, map[string]any{"tag": chatTagView{t.ID, t.Name, t.Parent}})
}

func (h *Handler) updateChatTag(w http.ResponseWriter, r *http.Request) {
	var in chatTagView
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Channels) || !panelapi.Decode(w, r, &in) {
		return
	}
	t, err := h.Store.UpdateChannelTag(r.Context(), id, in.Name, in.Parent)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"tag": chatTagView{t.ID, t.Name, t.Parent}})
}

func (h *Handler) deleteChatTag(w http.ResponseWriter, r *http.Request) {
	id, ok := adID(w, r)
	if !ok || !h.require(w, r, admin.Channels) {
		return
	}
	if err := h.Store.DeleteChannelTag(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}
