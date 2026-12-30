package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/helper"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// Posting through the platform's helper bots. With no helper service every
// route answers "not available" and the app shows nothing of it.

func (h *Handler) helperRoutes(m *http.ServeMux) {
	m.HandleFunc("GET /api/helper", h.helperState)
	m.HandleFunc("POST /api/helper/check", h.helperCheck)
	m.HandleFunc("POST /api/helper/banners/{id}/send", h.helperSend)
	m.HandleFunc("POST /api/helper/banners/{id}/publish", h.helperPublish)
	m.HandleFunc("GET /api/helper/posts", h.helperPosts)
	m.HandleFunc("DELETE /api/helper/posts/{chat}/{message}", h.helperDelete)
}

type helperView struct {
	Available bool `json:"available"`
	// OwnCapable is the bot's own last check: it posts premium emoji itself.
	OwnCapable bool `json:"own_capable"`
	// Helpers are the ones to add to a channel, GroupHelpers to a group.
	Helpers      []posterv1.Helper `json:"helpers"`
	GroupHelpers []posterv1.Helper `json:"group_helpers"`
	Chats        []posterv1.Chat   `json:"chats"`
}

// ready checks the admin and that helpers are there, enrolling on the way.
func (h *Handler) ready(w http.ResponseWriter, r *http.Request) bool {
	if !h.require(w, r, admin.Banners) {
		return false
	}
	if h.Helper == nil || !h.Helper.Client().Ensure(r.Context(), r.Header.Get(panelv1.HeaderIdentity)) {
		panelapi.Fail(w, http.StatusNotImplemented, "unavailable")
		return false
	}
	return true
}

// helperErr passes on the service's reason, for the app to put into words.
func (h *Handler) helperErr(w http.ResponseWriter, err error) {
	var we *errorsv1.Error
	if errors.As(err, &we) && errorsv1.Reason(err) != "" {
		body := map[string]string{"error": errorsv1.Reason(err)}
		if after := we.Details[posterv1.DetailRetryAfter]; after != "" {
			body[posterv1.DetailRetryAfter] = after
		}
		panelapi.Reply(w, http.StatusConflict, body)
		return
	}
	h.Log.Warn("asking the helper service", "err", err)
	panelapi.Fail(w, http.StatusBadGateway, "unavailable")
}

func (h *Handler) helperState(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Banners) {
		return
	}
	v := helperView{Helpers: []posterv1.Helper{}, GroupHelpers: []posterv1.Helper{}, Chats: []posterv1.Chat{}}
	state, err := h.Store.PremiumState(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	v.OwnCapable = state.Checked && state.Capable
	ctx := r.Context()
	if h.Helper != nil && h.Features.On(ctx, texts.FeatureHelper) && h.Helper.Client().Ensure(ctx, r.Header.Get(panelv1.HeaderIdentity)) {
		v.Available = true
		v.Helpers = h.suggested(ctx, posterv1.Channel)
		v.GroupHelpers = h.suggested(ctx, posterv1.Group)
		if c, err := h.Helper.Client().Chats(ctx); err != nil {
			h.Log.Warn("listing helper chats", "err", err)
		} else {
			v.Chats = panelapi.List(c.Chats)
		}
	}
	panelapi.Reply(w, http.StatusOK, v)
}

// suggested are the helpers worth adding to a chat of that type, best first:
// those that keep premium emoji there, else any that can post.
func (h *Handler) suggested(ctx context.Context, target posterv1.Target) []posterv1.Helper {
	s, err := h.Helper.Client().Suggest(ctx, target, true)
	if err == nil && len(s.Helpers) == 0 {
		s, err = h.Helper.Client().Suggest(ctx, target, false)
	}
	if err != nil {
		h.Log.Warn("asking which helper to add", "target", target, "err", err)
	}
	return panelapi.List(s.Helpers)
}

func (h *Handler) helperCheck(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Chat int64 `json:"chat_id"`
	}
	if !h.ready(w, r) || !panelapi.Decode(w, r, &in) {
		return
	}
	s, err := h.Helper.Client().Standing(r.Context(), in.Chat)
	if err != nil {
		h.helperErr(w, err)
		return
	}
	s.Helpers = panelapi.List(s.Helpers)
	panelapi.Reply(w, http.StatusOK, s)
}

// helperBanner is the banner of the path, and what a helper is asked to post.
func (h *Handler) helperBanner(w http.ResponseWriter, r *http.Request) (store.Banner, bool) {
	id, ok := adID(w, r)
	if !ok {
		return store.Banner{}, false
	}
	b, err := h.Store.Banner(r.Context(), id)
	if err != nil {
		h.storeErr(w, err)
		return store.Banner{}, false
	}
	if b.Content.Text == "" && b.Content.Media == nil {
		panelapi.Fail(w, http.StatusConflict, "banner_needs_content")
		return store.Banner{}, false
	}
	return b, true
}

type askInput struct {
	// RequestID is made by the app once per press, so a retry posts once.
	RequestID string `json:"request_id"`
	Helper    string `json:"helper"`
	Chat      int64  `json:"chat_id"`
}

func readAsk(w http.ResponseWriter, r *http.Request) (askInput, bool) {
	var in askInput
	if !panelapi.Decode(w, r, &in) {
		return in, false
	}
	if in.RequestID == "" || len(in.RequestID) > 64 {
		invalidField(w, "request_id")
		return in, false
	}
	return in, true
}

func (h *Handler) helperSend(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w, r) {
		return
	}
	in, ok := readAsk(w, r)
	if !ok {
		return
	}
	b, ok := h.helperBanner(w, r)
	if !ok {
		return
	}
	content, err := h.Helper.Content(r.Context(), b.Content, markup(b.Buttons))
	if err != nil {
		h.helperErr(w, err)
		return
	}
	reply, err := h.Helper.Client().Send(r.Context(), posterv1.SendRequest{RequestID: "me:" + in.RequestID,
		Identity: r.Header.Get(panelv1.HeaderIdentity), Helper: in.Helper, Content: content})
	if err != nil {
		h.helperErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, reply)
}

func (h *Handler) helperPublish(w http.ResponseWriter, r *http.Request) {
	if !h.ready(w, r) {
		return
	}
	in, ok := readAsk(w, r)
	if !ok {
		return
	}
	if in.Chat >= 0 {
		invalidField(w, "chat_id")
		return
	}
	b, ok := h.helperBanner(w, r)
	if !ok {
		return
	}
	reply, err := h.Helper.Publish(r.Context(), helper.Request{ID: "now:" + in.RequestID, Chat: in.Chat, Content: b.Content,
		Buttons: markup(b.Buttons)})
	if err != nil {
		h.helperErr(w, err)
		return
	}
	err = h.Store.SaveHelperPost(r.Context(), store.HelperPost{Chat: in.Chat, Message: reply.MessageID, Banner: b.ID, Helper: reply.Helper})
	if err != nil {
		h.Log.Error("a helper post was made but not recorded", "chat", in.Chat, "message", reply.MessageID, "err", err)
	}
	panelapi.Reply(w, http.StatusOK, reply)
}

type helperPostView struct {
	Chat     int64  `json:"chat_id"`
	Message  int64  `json:"message_id"`
	Banner   int32  `json:"banner_id"`
	Helper   string `json:"helper"`
	PostedAt int64  `json:"posted_at"`
}

func (h *Handler) helperPosts(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Banners) {
		return
	}
	posts, err := h.Store.HelperPosts(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]helperPostView, len(posts))
	for i, p := range posts {
		out[i] = helperPostView{p.Chat, p.Message, p.Banner, p.Helper, p.PostedAt.UnixMilli()}
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) helperDelete(w http.ResponseWriter, r *http.Request) {
	chat, err1 := strconv.ParseInt(r.PathValue("chat"), 10, 64)
	message, err2 := strconv.ParseInt(r.PathValue("message"), 10, 64)
	if err1 != nil || err2 != nil || chat >= 0 || message <= 0 {
		invalidField(w, "message_id")
		return
	}
	if !h.ready(w, r) {
		return
	}
	// The service deletes only this instance's posts, whatever is asked.
	if err := h.Helper.Client().Delete(r.Context(), chat, message); err != nil {
		h.helperErr(w, err)
		return
	}
	if err := h.Store.DeleteHelperPost(r.Context(), chat, message); err != nil {
		h.storeErr(w, err)
		return
	}
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}
