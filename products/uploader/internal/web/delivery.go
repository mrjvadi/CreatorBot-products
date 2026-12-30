package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/sendplan"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Delivery rendering (Lane B): the per-code card, the instance settings page
// and the preview chats. Everything here is also reachable from the bot's
// commands; both call the same store methods.
//
//	GET  /api/codes/{slug}/delivery            any admin
//	PUT  /api/codes/{slug}/delivery            manage_codes
//	POST /api/codes/{slug}/delivery/cover      manage_codes (asks the admin to send a photo to the bot)
//	POST /api/codes/{slug}/preview             manage_codes
//	GET|PUT /api/settings/delivery             manage_settings
//	GET  /api/previews                         manage_codes or manage_settings
//	POST /api/previews, DELETE /api/previews/{chat}   manage_settings

// deliveryStore is what these routes need beyond the central Store.
type deliveryStore interface {
	DeliverySettings(ctx context.Context) (code.DeliverySettings, error)
	SaveDeliverySettings(ctx context.Context, v code.DeliverySettings) error
	CodeDeliveries(ctx context.Context, id code.ID) (int, error)
	PreviewChats(ctx context.Context) ([]store.PreviewChat, error)
	AddPreviewChat(ctx context.Context, chatID int64, title string) error
	RemovePreviewChat(ctx context.Context, chatID int64) error
}

// ExtCoverRequest is the Options.Ext key under which the host wires the
// function that puts an admin into "send me the cover photo" in the bot
// (bot.RequestCover bound to the bot's conversation state).
const ExtCoverRequest = "delivery.cover_request"

// CoverRequester starts the cover conversation. pos is a 1-based item number
// or "all".
type CoverRequester func(ctx context.Context, admin int64, id code.ID, slug code.Slug, pos string) error

func init() { registrars = append(registrars, registerDelivery) }

func registerDelivery(h *Handler, mux *http.ServeMux) {
	ds, ok := storeAs[deliveryStore](h)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/codes/{slug}/delivery", func(w http.ResponseWriter, r *http.Request) { h.getDelivery(w, r, ds) })
	mux.HandleFunc("PUT /api/codes/{slug}/delivery", func(w http.ResponseWriter, r *http.Request) { h.putDelivery(w, r, ds) })
	mux.HandleFunc("POST /api/codes/{slug}/delivery/cover", h.requestCover)
	mux.HandleFunc("POST /api/codes/{slug}/preview", func(w http.ResponseWriter, r *http.Request) { h.sendPreview(w, r, ds) })
	mux.HandleFunc("GET /api/settings/delivery", func(w http.ResponseWriter, r *http.Request) { h.getDeliverySettings(w, r, ds) })
	mux.HandleFunc("PUT /api/settings/delivery", func(w http.ResponseWriter, r *http.Request) { h.putDeliverySettings(w, r, ds) })
	mux.HandleFunc("GET /api/previews", func(w http.ResponseWriter, r *http.Request) { h.listPreviews(w, r, ds) })
	mux.HandleFunc("POST /api/previews", func(w http.ResponseWriter, r *http.Request) { h.addPreview(w, r, ds) })
	mux.HandleFunc("DELETE /api/previews/{chat}", func(w http.ResponseWriter, r *http.Request) { h.removePreview(w, r, ds) })
}

// ── per code ───────────────────────────────────────────────────────────────

type deliveryItemView struct {
	Position        int    `json:"position"`
	Kind            string `json:"kind"`
	Caption         string `json:"caption"`
	Formatted       bool   `json:"formatted"` // the caption carries bold/links/spoilers
	CaptionAbove    bool   `json:"caption_above"`
	CanCaptionAbove bool   `json:"can_caption_above"`
	CanCover        bool   `json:"can_cover"`
	Cover           bool   `json:"cover"`
	Stale           bool   `json:"stale"`
}

// planView says how the code will reach a user: the positions of each message
// or album, in order.
type planView struct {
	Album     bool  `json:"album"`
	Positions []int `json:"positions"`
}

type codeDeliveryView struct {
	Protect      bool               `json:"protect"`
	Cap          int                `json:"cap"`
	Delivered    int                `json:"delivered"`
	Items        []deliveryItemView `json:"items"`
	Plan         []planView         `json:"plan"`
	CoverViaBot  bool               `json:"cover_via_bot"` // the host wired the cover conversation
	PreviewChats int                `json:"preview_chats"`
}

func (h *Handler) deliveryView(ctx context.Context, ds deliveryStore, c code.Code) codeDeliveryView {
	v := codeDeliveryView{Protect: c.ProtectContent, Cap: c.Gates.MaxTotalDeliveries,
		Items: make([]deliveryItemView, 0, len(c.Items)), Plan: []planView{}}
	if n, err := ds.CodeDeliveries(ctx, c.ID); err == nil {
		v.Delivered = n
	} else {
		h.log.Warn("count deliveries", "slug", c.Slug, "err", err)
	}
	if chats, err := ds.PreviewChats(ctx); err == nil {
		v.PreviewChats = len(chats)
	}
	_, v.CoverViaBot = ext[CoverRequester](h, ExtCoverRequest)
	for _, it := range c.Items {
		v.Items = append(v.Items, deliveryItemView{
			Position: it.Position, Kind: string(it.Kind), Caption: it.Caption, Formatted: len(it.CaptionEntities) > 0,
			CaptionAbove: it.CaptionAbove, CanCaptionAbove: code.SupportsCaptionAbove(it.Kind),
			CanCover: it.Kind == code.KindVideo, Cover: it.Cover.IsSet(), Stale: !it.HoldsNoToken() && it.TokenFingerprint != h.fp && !it.Storage.IsSet(),
		})
	}
	for _, p := range code.Render(code.RenderInput{Code: c, Fingerprint: h.fp, NoSignature: true}).Plans {
		pv := planView{Album: p.Album, Positions: make([]int, 0, len(p.Items))}
		for _, it := range p.Items {
			pv.Positions = append(pv.Positions, it.Src.Position)
		}
		v.Plan = append(v.Plan, pv)
	}
	return v
}

func (h *Handler) getDelivery(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	reply(w, http.StatusOK, h.deliveryView(r.Context(), ds, c))
}

type codeDeliveryUpdate struct {
	Protect *bool `json:"protect"`
	Cap     *int  `json:"cap"`
	Items   []struct {
		Position     int   `json:"position"`
		CaptionAbove *bool `json:"caption_above"`
		ClearCover   bool  `json:"clear_cover"`
	} `json:"items"`
}

func (h *Handler) putDelivery(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	var u codeDeliveryUpdate
	if !decode(w, r, &u) {
		return
	}
	if h.refuseOff(w, r, switches.Protect, u.Protect != nil && *u.Protect && !c.ProtectContent) ||
		h.refuseOff(w, r, switches.CodeLimits, u.Cap != nil && *u.Cap > 0 && *u.Cap != c.Gates.MaxTotalDeliveries) {
		return
	}
	if u.Protect != nil {
		c.ProtectContent = *u.Protect
	}
	if u.Cap != nil {
		if *u.Cap < 0 {
			fail(w, http.StatusBadRequest, "the cap cannot be negative (0 means no cap)")
			return
		}
		c.Gates.MaxTotalDeliveries = *u.Cap
	}
	items := append([]code.Item(nil), c.Items...)
	for _, e := range u.Items {
		i := indexOfPosition(items, e.Position)
		if i < 0 {
			fail(w, http.StatusBadRequest, "no item at position "+strconv.Itoa(e.Position))
			return
		}
		if e.CaptionAbove != nil {
			if *e.CaptionAbove && !code.SupportsCaptionAbove(items[i].Kind) {
				fail(w, http.StatusBadRequest, "Telegram shows the caption above the media only for photos, videos and animations")
				return
			}
			items[i].CaptionAbove = *e.CaptionAbove
		}
		if e.ClearCover {
			items[i].Cover = code.Cover{}
		}
	}
	c.Items = items
	if err := c.Validate(); err != nil {
		fail(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), "code: "))
		return
	}
	c.UpdatedAt = h.now()
	if err := h.store.SaveCode(r.Context(), c); err != nil {
		h.log.Error("save delivery options", "slug", c.Slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, h.deliveryView(r.Context(), ds, c))
}

func indexOfPosition(items []code.Item, pos int) int {
	for i, it := range items {
		if it.Position == pos {
			return i
		}
	}
	return -1
}

// requestCover asks the admin, in the bot, for the cover photo. The panel
// cannot upload a file (the bot's file_ids only exist for photos the bot
// receives), so it starts the same conversation the /cover command starts.
func (h *Handler) requestCover(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	req, ok := ext[CoverRequester](h, ExtCoverRequest)
	if !ok {
		fail(w, http.StatusServiceUnavailable, "setting a cover from the panel is not available here")
		return
	}
	var body struct {
		Position *int `json:"position"` // nil: every video
	}
	if !decode(w, r, &body) {
		return
	}
	pos := "all"
	if body.Position != nil {
		i := indexOfPosition(c.Items, *body.Position)
		if i < 0 || c.Items[i].Kind != code.KindVideo {
			fail(w, http.StatusBadRequest, "that item is not a video")
			return
		}
		pos = strconv.Itoa(i + 1)
	} else {
		videos := 0
		for _, it := range c.Items {
			if it.Kind == code.KindVideo {
				videos++
			}
		}
		if videos == 0 {
			fail(w, http.StatusBadRequest, "this code has no video")
			return
		}
	}
	me := adminOf(r).TelegramID
	if err := req(r.Context(), me, c.ID, c.Slug, pos); err != nil {
		h.log.Error("request cover", "slug", c.Slug, "err", err)
		fail(w, http.StatusInternalServerError, "could not start")
		return
	}
	prompt := "عکس کاور را برای کد " + string(c.Slug) + " همین‌جا بفرستید (برای انصراف /cancel)."
	if h.msg != nil {
		if _, err := h.msg.SendMessage(r.Context(), me, prompt, nil); err != nil {
			// They have to have started the bot to receive it.
			fail(w, http.StatusBadGateway, "could not message you in the bot; open the bot and press Start first")
			return
		}
	}
	reply(w, http.StatusOK, map[string]bool{"waiting": true})
}

type previewResultView struct {
	ChatID int64  `json:"chat_id"`
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
}

func (h *Handler) sendPreview(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	if !h.require(w, r, admin.ManageCodes) {
		return
	}
	c, ok := h.loadCode(w, r)
	if !ok {
		return
	}
	t, ok := h.msg.(sendplan.Telegram)
	if !ok {
		fail(w, http.StatusServiceUnavailable, "previews are not available here")
		return
	}
	if c.IsEmpty() {
		fail(w, http.StatusBadRequest, "this code has no files")
		return
	}
	if c.FromSharedArchive() && !h.archiveOpen(r.Context()) {
		fail(w, http.StatusConflict, "the shared archive is switched off")
		return
	}
	if len(c.Items) > 0 && c.Items[0].Kind == code.KindRef {
		fail(w, http.StatusBadRequest, "archive files cannot be previewed")
		return
	}
	chats, err := ds.PreviewChats(r.Context())
	if err != nil {
		h.log.Error("preview chats", "err", err)
		fail(w, http.StatusInternalServerError, "could not load")
		return
	}
	if len(chats) == 0 {
		fail(w, http.StatusBadRequest, "no preview chat is set up")
		return
	}
	ids := make([]int64, len(chats))
	for i, p := range chats {
		ids[i] = p.ChatID
	}
	set, _ := ds.DeliverySettings(r.Context())
	out := make([]previewResultView, 0, len(ids))
	for _, res := range sendplan.Preview(r.Context(), t, ids, c, set, h.fp) {
		v := previewResultView{ChatID: res.Chat, OK: res.Err == nil}
		if res.Err != nil {
			v.Error = "failed"
			var api *tg.APIError
			if errors.As(res.Err, &api) && api.Description != "" {
				v.Error = api.Description
			}
		}
		out = append(out, v)
	}
	reply(w, http.StatusOK, out)
}

// ── instance settings ──────────────────────────────────────────────────────

type deliverySettingsBody struct {
	Signature                string `json:"signature"`
	SignatureOn              bool   `json:"signature_on"`
	RemoveLinks              bool   `json:"remove_links"`
	DefaultProtect           bool   `json:"default_protect"`
	DefaultAutoDeleteMin     *int   `json:"default_autodelete_min,omitempty"`
	DefaultAutoDeleteSeconds *int   `json:"default_autodelete_seconds,omitempty"`
	WarnText                 string `json:"warn_text"`
	WarnOff                  bool   `json:"warn_off"`
	WarnKeep                 bool   `json:"warn_keep"`
}

type deliverySettingsView struct {
	deliverySettingsBody
	DefaultWarnText string `json:"default_warn_text"`
	MaxSignature    int    `json:"max_signature"`
	MaxWarnText     int    `json:"max_warn_text"`
}

func legacyDelayMinutes(seconds int) int { return (seconds + 59) / 60 }

func readDelaySeconds(seconds, minutes *int, current int) (int, bool) {
	if seconds != nil {
		return *seconds, *seconds >= 0 && *seconds <= code.MaxAutoDeleteSeconds
	}
	if minutes == nil {
		return current, true
	}
	if *minutes < 0 || *minutes > code.MaxAutoDeleteSeconds/60 {
		return 0, false
	}
	// A legacy form can echo the rounded view while saving unrelated fields.
	if *minutes == legacyDelayMinutes(current) {
		return current, true
	}
	return *minutes * 60, true
}

func viewDeliverySettings(s code.DeliverySettings) deliverySettingsView {
	legacy := legacyDelayMinutes(s.DefaultAutoDeleteSeconds)
	return deliverySettingsView{
		deliverySettingsBody: deliverySettingsBody{
			Signature: s.Signature, SignatureOn: s.SignatureOn, RemoveLinks: s.RemoveLinks,
			DefaultProtect: s.DefaultProtect, DefaultAutoDeleteMin: &legacy, DefaultAutoDeleteSeconds: &s.DefaultAutoDeleteSeconds,
			WarnText: s.WarnText, WarnOff: s.WarnOff, WarnKeep: s.WarnKeep,
		},
		DefaultWarnText: code.DefaultWarnText, MaxSignature: code.MaxSignatureLen, MaxWarnText: code.MaxWarnTextLen,
	}
}

func (h *Handler) getDeliverySettings(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	s, err := ds.DeliverySettings(r.Context())
	if err != nil {
		h.log.Error("delivery settings", "err", err)
		fail(w, http.StatusInternalServerError, "could not load")
		return
	}
	reply(w, http.StatusOK, viewDeliverySettings(s))
}

func (h *Handler) putDeliverySettings(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	var b deliverySettingsBody
	if !decode(w, r, &b) {
		return
	}
	current, err := ds.DeliverySettings(r.Context())
	if err != nil {
		h.log.Error("delivery settings", "err", err)
		fail(w, http.StatusInternalServerError, "could not load")
		return
	}
	seconds, valid := readDelaySeconds(b.DefaultAutoDeleteSeconds, b.DefaultAutoDeleteMin, current.DefaultAutoDeleteSeconds)
	if !valid {
		fail(w, http.StatusBadRequest, "auto-delete must be between 0 and 172800 seconds")
		return
	}
	s := code.DeliverySettings{
		Signature: b.Signature, SignatureOn: b.SignatureOn, RemoveLinks: b.RemoveLinks,
		DefaultProtect: b.DefaultProtect, DefaultAutoDeleteSeconds: seconds,
		WarnText: b.WarnText, WarnOff: b.WarnOff, WarnKeep: b.WarnKeep,
	}
	if err := ds.SaveDeliverySettings(r.Context(), s); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			fail(w, http.StatusBadRequest, strings.TrimSuffix(strings.TrimPrefix(err.Error(), "code: "), ": "+store.ErrInvalid.Error()))
			return
		}
		h.log.Error("save delivery settings", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, viewDeliverySettings(s))
}

// ── preview chats ──────────────────────────────────────────────────────────

type previewChatView struct {
	ChatID int64  `json:"chat_id"`
	Title  string `json:"title"`
}

func (h *Handler) listPreviews(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	if !h.requireAny(w, r, admin.ManageCodes, admin.ManageSettings) {
		return
	}
	chats, err := ds.PreviewChats(r.Context())
	if err != nil {
		h.log.Error("preview chats", "err", err)
		fail(w, http.StatusInternalServerError, "could not load")
		return
	}
	out := make([]previewChatView, 0, len(chats))
	for _, p := range chats {
		out = append(out, previewChatView{ChatID: p.ChatID, Title: p.Title})
	}
	reply(w, http.StatusOK, out)
}

func (h *Handler) addPreview(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	var b previewChatView
	if !decode(w, r, &b) {
		return
	}
	if err := ds.AddPreviewChat(r.Context(), b.ChatID, b.Title); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			fail(w, http.StatusBadRequest, strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error()))
			return
		}
		h.log.Error("add preview chat", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	h.listPreviews(w, r, ds)
}

func (h *Handler) removePreview(w http.ResponseWriter, r *http.Request, ds deliveryStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	chat, err := strconv.ParseInt(r.PathValue("chat"), 10, 64)
	if err != nil || chat == 0 {
		fail(w, http.StatusBadRequest, "the chat id must be a number")
		return
	}
	if err := ds.RemovePreviewChat(r.Context(), chat); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusNotFound, "no such preview chat")
			return
		}
		h.log.Error("remove preview chat", "err", err)
		fail(w, http.StatusInternalServerError, "could not remove")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
