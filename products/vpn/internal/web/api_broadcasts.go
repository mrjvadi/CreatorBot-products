package web

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/announce"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Announcer is the broadcasts of this bot; *announce.Service implements it.
type Announcer interface {
	Audiences(ctx context.Context) (map[string]int, error)
	Preview(ctx context.Context, chat int64, p broadcast.Post) error
	Start(ctx context.Context, p broadcast.Post) (broadcast.Post, bool, error)
	Draft(ctx context.Context, p broadcast.Post) (broadcast.Post, error)
	Confirm(ctx context.Context, id int64) (broadcast.Post, error)
	List(ctx context.Context) ([]broadcast.Post, error)
	Pause(ctx context.Context, id int64) (broadcast.Post, error)
	Resume(ctx context.Context, id int64) (broadcast.Post, error)
	Cancel(ctx context.Context, id int64) (broadcast.Post, error)
	DeleteMessages(ctx context.Context, id int64) (broadcast.Post, error)
}

//nolint:gochecknoglobals // words read from the embedded files
var (
	msgBusy      = lang.M("web.broadcast.busy")
	msgNobody    = lang.M("web.broadcast.nobody")
	msgState     = lang.M("web.broadcast.changed")
	msgMessage   = lang.M("web.broadcast.bad_message")
	msgOff       = lang.M("web.broadcast.off")
	msgNoPreview = lang.M("web.broadcast.preview_failed")
)

type messageBody struct {
	Text        string `json:"text"`
	ButtonTitle string `json:"button_title"`
	ButtonURL   string `json:"button_url"`
}

// postBody is a message with the Feed's options.
type postBody struct {
	messageBody
	Key               string `json:"key"`
	Audience          string `json:"audience"`
	Kind              string `json:"kind"`
	Pin               bool   `json:"pin"`
	ParseHTML         bool   `json:"parse_html"`
	AutoDeleteMinutes int    `json:"auto_delete_minutes"`
}

func (b postBody) post(by int64) broadcast.Post {
	return broadcast.Post{Kind: b.Kind, Text: b.Text, ButtonTitle: b.ButtonTitle, ButtonURL: b.ButtonURL, Pin: b.Pin,
		ParseHTML: b.ParseHTML, AutoDeleteAfter: time.Duration(b.AutoDeleteMinutes) * time.Minute,
		Audience: b.Audience, Key: b.Key, CreatedBy: by}
}

type broadcastView struct {
	ID          int64      `json:"id"`
	Kind        string     `json:"kind"`
	Text        string     `json:"text"`
	ButtonTitle string     `json:"button_title"`
	ButtonURL   string     `json:"button_url"`
	Audience    string     `json:"audience"`
	Status      string     `json:"status"`
	Reason      string     `json:"reason"`
	WaitUntil   *time.Time `json:"wait_until"`
	CreatedAt   time.Time  `json:"created_at"`
	FinishedAt  *time.Time `json:"finished_at"`
	Total       int        `json:"total"`
	Left        int        `json:"left"`
	Sent        int        `json:"sent"`
	Failed      int        `json:"failed"`
	Blocked     int        `json:"blocked"`
	Unknown     int        `json:"unknown"`

	Pin               bool       `json:"pin"`
	AutoDeleteMinutes int        `json:"auto_delete_minutes"`
	Messages          int        `json:"messages"`
	Deleted           int        `json:"deleted"`
	DeleteRequestedAt *time.Time `json:"delete_requested_at"`
}

func viewBroadcast(p broadcast.Post) broadcastView {
	v := broadcast.ViewOf(p)
	// a queued one is being sent, as far as this page has ever said
	if v.Status == broadcast.PostQueued {
		v.Status = broadcast.PostRunning
	}
	// people who joined during the run are reached too
	done := v.Sent + v.Failed + v.Blocked + p.Unknown
	total := max(v.Total, done)
	left := total - done
	if v.Status == broadcast.PostDone {
		left = 0
	}
	return broadcastView{ID: v.ID, Kind: v.Kind, Text: v.Text, ButtonTitle: v.ButtonTitle, ButtonURL: v.ButtonURL,
		Audience: v.Audience, Status: v.Status, Reason: v.LastError, WaitUntil: v.LimitedUntil, CreatedAt: v.CreatedAt,
		FinishedAt: v.FinishedAt, Total: total, Left: left, Sent: v.Sent, Failed: v.Failed, Blocked: v.Blocked,
		Unknown: p.Unknown, Pin: v.Pin, AutoDeleteMinutes: v.AutoDeleteMinutes, Messages: v.Messages,
		Deleted: v.Deleted, DeleteRequestedAt: v.DeleteRequestedAt}
}

func (h *Handler) broadcastRoutes(m router) {
	m.HandleFunc("GET /api/broadcasts", h.announcing(h.listBroadcasts))
	m.HandleFunc("POST /api/broadcasts", h.announcing(h.startBroadcast))
	m.HandleFunc("POST /api/broadcasts/preview", h.announcing(h.previewBroadcast))
	m.HandleFunc("POST /api/broadcasts/draft", h.announcing(h.draftBroadcast))
	for action, move := range map[string]func(Announcer) func(context.Context, int64) (broadcast.Post, error){
		"confirm":         func(a Announcer) func(context.Context, int64) (broadcast.Post, error) { return a.Confirm },
		"pause":           func(a Announcer) func(context.Context, int64) (broadcast.Post, error) { return a.Pause },
		"resume":          func(a Announcer) func(context.Context, int64) (broadcast.Post, error) { return a.Resume },
		"cancel":          func(a Announcer) func(context.Context, int64) (broadcast.Post, error) { return a.Cancel },
		"delete-messages": func(a Announcer) func(context.Context, int64) (broadcast.Post, error) { return a.DeleteMessages },
	} {
		m.HandleFunc("POST /api/broadcasts/{id}/"+action, h.announcing(h.moveBroadcast(action, move)))
	}
}

// announcing lets only an admin of the customers through, on a bot that sends.
func (h *Handler) announcing(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case !h.require(w, r, admin.Users):
		case h.Broadcasts == nil:
			fail(w, http.StatusServiceUnavailable, "unavailable", msgNoSales)
		default:
			next(w, r)
		}
	}
}

func (h *Handler) broadcastErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, announce.ErrOff):
		fail(w, http.StatusForbidden, "off", msgOff)
	case errors.Is(err, broadcast.ErrInvalid):
		fail(w, http.StatusBadRequest, "invalid", msgMessage)
	case errors.Is(err, broadcast.ErrBusy):
		fail(w, http.StatusConflict, "busy", msgBusy)
	case errors.Is(err, broadcast.ErrNobody):
		fail(w, http.StatusConflict, "nobody", msgNobody)
	case errors.Is(err, broadcast.ErrState):
		fail(w, http.StatusConflict, "state", msgState)
	case errors.Is(err, broadcast.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
	default:
		h.storeErr(w, err)
	}
}

func (h *Handler) listBroadcasts(w http.ResponseWriter, r *http.Request) {
	list, err := h.Broadcasts.List(r.Context())
	if err != nil {
		h.broadcastErr(w, err)
		return
	}
	counts, err := h.Broadcasts.Audiences(r.Context())
	if err != nil {
		h.broadcastErr(w, err)
		return
	}
	items := make([]broadcastView, 0, len(list))
	for _, b := range list {
		items = append(items, viewBroadcast(b))
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": items, "audiences": counts})
}

// previewBroadcast sends the message to the asking admin only.
func (h *Handler) previewBroadcast(w http.ResponseWriter, r *http.Request) {
	var b postBody
	if !decode(w, r, &b) {
		return
	}
	who := adminOf(r).TelegramID
	err := h.Broadcasts.Preview(r.Context(), who, b.post(who))
	var api *tg.APIError
	switch {
	case errors.Is(err, broadcast.ErrInvalid):
		h.broadcastErr(w, err)
	case errors.As(err, &api), errors.Is(err, tg.ErrNetwork), errors.Is(err, tg.ErrTimeout):
		fail(w, http.StatusBadGateway, "telegram", msgNoPreview)
	case err != nil:
		h.broadcastErr(w, err)
	default:
		panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

func (h *Handler) startBroadcast(w http.ResponseWriter, r *http.Request) {
	var b postBody
	if !decode(w, r, &b) {
		return
	}
	if b.Key == "" || len(b.Key) > 64 {
		badField(w, "key", msgInvalid)
		return
	}
	bc, created, err := h.Broadcasts.Start(r.Context(), b.post(adminOf(r).TelegramID))
	if err != nil {
		h.broadcastErr(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
		h.audit(r, "broadcast.start", idTarget64("broadcast", bc.ID), map[string]any{"audience": bc.Audience, "total": bc.Total})
	}
	panelapi.Reply(w, status, map[string]any{"broadcast": viewBroadcast(bc)})
}

// draftBroadcast opens a copy or forward; the message comes through the bot.
func (h *Handler) draftBroadcast(w http.ResponseWriter, r *http.Request) {
	var b postBody
	if !decode(w, r, &b) {
		return
	}
	bc, err := h.Broadcasts.Draft(r.Context(), b.post(adminOf(r).TelegramID))
	if err != nil {
		h.broadcastErr(w, err)
		return
	}
	h.audit(r, "broadcast.draft", idTarget64("broadcast", bc.ID), map[string]any{"audience": bc.Audience})
	panelapi.Reply(w, http.StatusCreated, map[string]any{"broadcast": viewBroadcast(bc)})
}

func (h *Handler) moveBroadcast(action string, pick func(Announcer) func(context.Context, int64) (broadcast.Post, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID64(w, r)
		if !ok {
			return
		}
		bc, err := pick(h.Broadcasts)(r.Context(), id)
		if err != nil {
			h.broadcastErr(w, err)
			return
		}
		h.audit(r, "broadcast."+action, idTarget64("broadcast", id), nil)
		panelapi.Reply(w, http.StatusOK, map[string]any{"broadcast": viewBroadcast(bc)})
	}
}
