package web

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// The panel's broadcast page. The routes of a broadcast are kit/broadcast's;
// this file adds what only the uploader has: broadcasting a code, and the
// picker for it (GET /api/broadcasts/codes?q=).

type (
	broadcastView   = broadcast.View
	broadcastCreate = broadcast.CreateBody
	draftCreate     = broadcast.DraftBody
)

func (h *Handler) broadcastRoutes(mux *http.ServeMux) {
	broadcast.Panel{
		Store: h.store, Invalid: store.ErrInvalid, NotFound: store.ErrNotFound,
		Allow:   func(w http.ResponseWriter, r *http.Request) bool { return h.require(w, r, admin.Broadcast) },
		Actor:   func(r *http.Request) int64 { return adminOf(r).TelegramID },
		Enabled: h.broadcastOn, Item: h.broadcastItem,
		Reply: reply, Fail: fail, Decode: decode, Log: h.log,
	}.Routes(mux)
	mux.HandleFunc("GET /api/broadcasts/codes", h.broadcastCodes)
}

// broadcastOn is the owner's switch.
func (h *Handler) broadcastOn(ctx context.Context) bool {
	r, ok := storeAs[switches.Reader](h)
	return !ok || switches.On(ctx, r, h.log, switches.Broadcast)
}

// broadcastItem is the code a code broadcast sends.
func (h *Handler) broadcastItem(w http.ResponseWriter, r *http.Request, slug string) (string, string, bool) {
	cd, blocker, ok := h.broadcastableCode(w, r, slug)
	if !ok {
		return "", "", false
	}
	if blocker != "" {
		fail(w, http.StatusConflict, blockerMessage(blocker))
		return "", "", false
	}
	return string(cd.ID), cd.Title, true
}

// ── the code picker ─────────────────────────────────────────────────────────

type broadcastCodeView struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
	Items int    `json:"items"`
	// Blocker is why this code cannot be broadcast (a Block* reason), or "".
	Blocker string `json:"blocker"`
}

func (h *Handler) broadcastCodes(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Broadcast) {
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	all, err := h.store.Codes(r.Context(), 200)
	if err != nil {
		h.log.Error("broadcast codes", "err", err)
		fail(w, http.StatusInternalServerError, "could not load codes")
		return
	}
	archiveOpen := h.archiveOpen(r.Context())
	out := []broadcastCodeView{}
	seen := map[code.Slug]bool{}
	add := func(c code.Code) {
		if seen[c.Slug] || len(out) >= 30 {
			return
		}
		seen[c.Slug] = true
		out = append(out, broadcastCodeView{Slug: string(c.Slug), Title: c.Title, Items: len(c.Items), Blocker: c.BroadcastBlocker(h.fp, h.now(), archiveOpen)})
	}
	// A code older than the newest 200 is still reachable by typing its slug.
	if slug, err := code.ParseSlug(q); err == nil {
		if c, err := h.store.CodeBySlug(r.Context(), slug); err == nil {
			add(c)
		}
	}
	for _, c := range all {
		if q == "" || strings.Contains(string(c.Slug), q) || strings.Contains(strings.ToLower(c.Title), q) {
			add(c)
		}
	}
	reply(w, http.StatusOK, out)
}

// broadcastableCode loads the named code and reports why it cannot be
// broadcast, writing the error response itself when it cannot be loaded.
func (h *Handler) broadcastableCode(w http.ResponseWriter, r *http.Request, raw string) (code.Code, string, bool) {
	slug, err := code.ParseSlug(strings.TrimSpace(raw))
	if err != nil {
		fail(w, http.StatusBadRequest, "pick a code to broadcast")
		return code.Code{}, "", false
	}
	c, err := h.store.CodeBySlug(r.Context(), slug)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			fail(w, http.StatusNotFound, "no such code")
			return code.Code{}, "", false
		}
		h.log.Error("broadcast code", "err", err)
		fail(w, http.StatusInternalServerError, "could not read the code")
		return code.Code{}, "", false
	}
	return c, c.BroadcastBlocker(h.fp, h.now(), h.archiveOpen(r.Context())), true
}

func blockerMessage(why string) string {
	switch why {
	case code.BlockDisabled:
		return "this code is disabled"
	case code.BlockExpired:
		return "this code has expired"
	case code.BlockEmpty:
		return "this code has no files yet"
	case code.BlockPassword:
		return "this code has a password; broadcasting it would bypass the password"
	case code.BlockLocks:
		return "this code has join locks; broadcasting it would bypass them"
	case code.BlockEntitlement:
		return "this code needs a subscription; broadcasting it would bypass that"
	case code.BlockArchive:
		return "the shared archive is switched off, so its codes cannot be broadcast"
	case code.BlockStale:
		return "this code's files were uploaded under another bot token and cannot be sent"
	}
	return "this code cannot be broadcast"
}
