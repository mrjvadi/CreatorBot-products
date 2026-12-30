package web

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The guardian bot («ربات محافظ») connection. The guardian's panel writes the
// pairing key from the OWNER'S BROWSER (the two bots never talk to each other).
//
//	GET    /api/guardian                  any admin       {connections:[...], bot_username}
//	PUT    /api/guardian                  manage_settings pair (or re-key) a guardian
//	PATCH  /api/guardian/{username}       manage_settings change mode / check_locks
//	DELETE /api/guardian/{username}       manage_settings disconnect (204)
//
// The key is never returned, logged or echoed; a request that fails says only
// which field was wrong. Every change is audited (store.auditCtx) by key id,
// never by value.

type guardianStore interface {
	PutGuardian(ctx context.Context, in store.GuardianPut) (store.GuardianLink, error)
	PatchGuardian(ctx context.Context, username string, mode *string, checkLocks *bool) (store.GuardianLink, error)
	DeleteGuardian(ctx context.Context, username string) error
	Guardians(ctx context.Context) ([]store.GuardianLink, error)
}

func init() { registrars = append(registrars, registerGuardian) }

func registerGuardian(h *Handler, mux *http.ServeMux) {
	gs, ok := storeAs[guardianStore](h)
	if !ok {
		return
	}
	mux.HandleFunc("GET /api/guardian", func(w http.ResponseWriter, r *http.Request) { h.listGuardians(w, r, gs) })
	mux.HandleFunc("PUT /api/guardian", func(w http.ResponseWriter, r *http.Request) { h.putGuardian(w, r, gs) })
	mux.HandleFunc("PATCH /api/guardian/{username}", func(w http.ResponseWriter, r *http.Request) { h.patchGuardian(w, r, gs) })
	mux.HandleFunc("DELETE /api/guardian/{username}", func(w http.ResponseWriter, r *http.Request) { h.deleteGuardian(w, r, gs) })
}

type guardianView struct {
	GuardianUsername string    `json:"guardian_username"`
	KeyID            int       `json:"key_id"`
	Mode             string    `json:"mode"`
	CheckLocks       bool      `json:"check_locks"`
	TargetUsername   string    `json:"target_username"` // the bot @name tickets are signed for
	ConnectedAt      time.Time `json:"connected_at"`
}

func viewGuardian(l store.GuardianLink) guardianView {
	return guardianView{GuardianUsername: l.Username, KeyID: int(l.KeyID), Mode: l.Mode, CheckLocks: l.CheckLocks, TargetUsername: l.Target, ConnectedAt: l.ConnectedAt}
}

func (h *Handler) listGuardians(w http.ResponseWriter, r *http.Request, gs guardianStore) {
	ls, err := gs.Guardians(r.Context())
	if err != nil {
		h.log.Error("list guardians", "err", err)
		fail(w, http.StatusInternalServerError, "could not read the guardians")
		return
	}
	out := struct {
		Connections []guardianView `json:"connections"`
		BotUsername string         `json:"bot_username"`
	}{Connections: make([]guardianView, 0, len(ls)), BotUsername: strings.ToLower(h.username)}
	for _, l := range ls {
		out.Connections = append(out.Connections, viewGuardian(l))
	}
	reply(w, http.StatusOK, out)
}

// decodeKey reads base64url (padded or not) and wants exactly 32 bytes.
func decodeGuardianKey(s string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimRight(strings.TrimSpace(s), "="))
	return b, err == nil && len(b) == 32
}

func (h *Handler) putGuardian(w http.ResponseWriter, r *http.Request, gs guardianStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	var body struct {
		GuardianUsername string  `json:"guardian_username"`
		KeyID            *int    `json:"key_id"`
		Key              string  `json:"key"`
		Mode             *string `json:"mode"`
		CheckLocks       *bool   `json:"check_locks"`
	}
	if !decode(w, r, &body) {
		return
	}
	name, ok := store.NormalizeGuardianName(body.GuardianUsername)
	if !ok {
		fail(w, http.StatusBadRequest, "guardian_username is not a bot username")
		return
	}
	if body.Mode != nil && *body.Mode != store.GuardianBoth && *body.Mode != store.GuardianOnly {
		fail(w, http.StatusBadRequest, "mode must be both or guardian_only")
		return
	}
	if body.Key == "" { // no key: change an existing connection's settings only
		if body.Mode == nil && body.CheckLocks == nil {
			fail(w, http.StatusBadRequest, "key is required")
			return
		}
		h.patch(w, r, gs, name, body.Mode, body.CheckLocks)
		return
	}
	if body.KeyID == nil || *body.KeyID < 0 || *body.KeyID > 65535 {
		fail(w, http.StatusBadRequest, "key_id must be 0..65535")
		return
	}
	key, ok := decodeGuardianKey(body.Key)
	if !ok {
		fail(w, http.StatusBadRequest, "key must be base64url of 32 bytes")
		return
	}
	l, err := gs.PutGuardian(r.Context(), store.GuardianPut{Username: name, KeyID: *body.KeyID, Key: key, Target: strings.ToLower(h.username), Mode: body.Mode, CheckLocks: body.CheckLocks})
	if errors.Is(err, store.ErrInvalid) {
		fail(w, http.StatusBadRequest, "too many guardians are connected; disconnect one first")
		return
	}
	if err != nil {
		h.log.Error("connect guardian", "guardian", name, "err", err)
		fail(w, http.StatusInternalServerError, "could not save the connection")
		return
	}
	reply(w, http.StatusOK, map[string]any{"guardian_username": l.Username, "key_id": int(l.KeyID)})
}

type guardianPatch struct {
	Mode       *string `json:"mode"`
	CheckLocks *bool   `json:"check_locks"`
}

func (h *Handler) patchGuardian(w http.ResponseWriter, r *http.Request, gs guardianStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	name, ok := store.NormalizeGuardianName(r.PathValue("username"))
	if !ok {
		fail(w, http.StatusBadRequest, "not a bot username")
		return
	}
	var body guardianPatch
	if !decode(w, r, &body) {
		return
	}
	if body.Mode == nil && body.CheckLocks == nil {
		fail(w, http.StatusBadRequest, "nothing to change")
		return
	}
	if body.Mode != nil && *body.Mode != store.GuardianBoth && *body.Mode != store.GuardianOnly {
		fail(w, http.StatusBadRequest, "mode must be both or guardian_only")
		return
	}
	h.patch(w, r, gs, name, body.Mode, body.CheckLocks)
}

func (h *Handler) patch(w http.ResponseWriter, r *http.Request, gs guardianStore, name string, mode *string, checkLocks *bool) {
	l, err := gs.PatchGuardian(r.Context(), name, mode, checkLocks)
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "this guardian is not connected")
	case err != nil:
		h.log.Error("update guardian", "guardian", name, "err", err)
		fail(w, http.StatusInternalServerError, "could not save the change")
	default:
		reply(w, http.StatusOK, viewGuardian(l))
	}
}

func (h *Handler) deleteGuardian(w http.ResponseWriter, r *http.Request, gs guardianStore) {
	if !h.require(w, r, admin.ManageSettings) {
		return
	}
	name, ok := store.NormalizeGuardianName(r.PathValue("username"))
	if !ok {
		fail(w, http.StatusBadRequest, "not a bot username")
		return
	}
	switch err := gs.DeleteGuardian(r.Context(), name); {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "this guardian is not connected")
	case err != nil:
		h.log.Error("disconnect guardian", "guardian", name, "err", err)
		fail(w, http.StatusInternalServerError, "could not disconnect")
	default:
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNoContent)
	}
}
