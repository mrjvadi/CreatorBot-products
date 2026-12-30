package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Operations: the bot's live status, pausing it, and acting on one user.

// ── status ─────────────────────────────────────────────────────────────────

type statusPage struct {
	Bot    status.Snapshot `json:"bot"`
	Paused bool            `json:"paused"`
	Deps   []depView       `json:"deps"`
	Queues queuesView      `json:"queues"`
	Now    time.Time       `json:"now"`
}

type depView struct {
	Name      string `json:"name"`
	OK        bool   `json:"ok"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type queuesView struct {
	AutoDeletes      int `json:"auto_deletes"`
	BroadcastDeletes int `json:"broadcast_deletes"`
	OpenBroadcasts   int `json:"open_broadcasts"`
}

func (h *Handler) getStatus(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusOK, h.statusSnapshot(r.Context()))
}

func (h *Handler) statusSnapshot(ctx context.Context) statusPage {
	page := statusPage{Now: h.now(), Deps: []depView{}}
	if h.status != nil {
		snap, err := h.status.Snapshot(ctx)
		if err != nil {
			// Redis is away: say so as a dependency, not as a 500 — the
			// rest of the page still means something.
			h.log.Warn("status snapshot", "err", err)
			page.Deps = append(page.Deps, depView{Name: "redis", OK: false, Error: err.Error()})
		}
		page.Bot = snap
	}
	if v, _ := h.store.Setting(ctx, bot.SettingPaused); v == "1" {
		page.Paused = true
	}
	for _, d := range h.deps {
		dctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		start := time.Now()
		err := d.Check(dctx)
		cancel()
		v := depView{Name: d.Name, OK: err == nil, LatencyMS: time.Since(start).Milliseconds()}
		if err != nil {
			v.Error = err.Error()
		}
		page.Deps = append(page.Deps, v)
	}
	if q, err := h.store.PendingCounts(ctx); err == nil {
		page.Queues = queuesView{AutoDeletes: q.AutoDeletes, BroadcastDeletes: q.BroadcastDeletes, OpenBroadcasts: q.OpenBroadcasts}
	} else {
		h.log.Warn("pending counts", "err", err)
	}
	return page
}

func (h *Handler) pause(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	var body struct {
		Paused bool `json:"paused"`
	}
	if !decode(w, r, &body) {
		return
	}
	v := "0"
	if body.Paused {
		v = "1"
	}
	if err := h.store.SetSetting(r.Context(), bot.SettingPaused, v); err != nil {
		h.log.Error("pause", "err", err)
		fail(w, http.StatusInternalServerError, "could not save")
		return
	}
	reply(w, http.StatusOK, map[string]bool{"paused": body.Paused})
}

// ── one user ───────────────────────────────────────────────────────────────

func userID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id == 0 {
		fail(w, http.StatusBadRequest, "telegram id must be a number")
		return 0, false
	}
	return id, true
}

func (h *Handler) getUser(w http.ResponseWriter, r *http.Request) {
	id, ok := userID(w, r)
	if !ok {
		return
	}
	u, err := h.store.User(r.Context(), id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusNotFound, "this person has never used the bot")
			return
		}
		h.log.Error("read user", "id", id, "err", err)
		fail(w, http.StatusInternalServerError, "could not read user")
		return
	}
	reply(w, http.StatusOK, viewUser(u))
}

func (h *Handler) banUser(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageUsers) {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var body struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	if err := h.store.BanUser(r.Context(), id, adminOf(r).TelegramID, body.Reason); err != nil {
		if errors.Is(err, store.ErrInvalid) {
			fail(w, http.StatusBadRequest, strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error()))
			return
		}
		h.log.Error("ban", "id", id, "err", err)
		fail(w, http.StatusInternalServerError, "could not ban")
		return
	}
	h.getUser(w, r)
}

func (h *Handler) unbanUser(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageUsers) {
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	if err := h.store.UnbanUser(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusConflict, "this person is not banned")
			return
		}
		h.log.Error("unban", "id", id, "err", err)
		fail(w, http.StatusInternalServerError, "could not unban")
		return
	}
	h.getUser(w, r)
}

// messageUser sends one message as the bot. The panel is the only place a
// text typed by an admin turns into a Telegram message, so the same limits
// as a broadcast apply.
func (h *Handler) messageUser(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageUsers) {
		return
	}
	if h.msg == nil {
		fail(w, http.StatusNotImplemented, "this panel cannot send messages")
		return
	}
	id, ok := userID(w, r)
	if !ok {
		return
	}
	var body struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &body) {
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" || len(text) > store.MaxBroadcastText {
		fail(w, http.StatusBadRequest, "the message must be 1 to 4000 characters")
		return
	}
	if _, err := h.msg.SendMessage(r.Context(), id, text, nil); err != nil {
		var apiErr *tg.APIError
		if errors.As(err, &apiErr) {
			switch {
			case apiErr.IsBlocked():
				_ = h.store.MarkBlocked(r.Context(), id)
				fail(w, http.StatusConflict, "this person has blocked the bot; the message cannot reach them")
				return
			case apiErr.Code == 400:
				fail(w, http.StatusConflict, "telegram refused: "+apiErr.Description)
				return
			}
		}
		h.log.Error("message user", "id", id, "err", err)
		fail(w, http.StatusBadGateway, "telegram did not accept the message")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
