package web

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"time"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/kit/secretbox"
)

// storeErr maps a store error to a short machine code the app translates.
func storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found")
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "conflict")
	case errors.Is(err, store.ErrInvalid):
		fail(w, http.StatusBadRequest, "invalid")
	case errors.Is(err, secretbox.ErrNoKey):
		fail(w, http.StatusServiceUnavailable, "no_key")
	default:
		fail(w, http.StatusInternalServerError, "internal")
	}
}

type targetView struct {
	ID               int64      `json:"id"`
	Kind             string     `json:"kind"`
	Label            string     `json:"label"`
	BotUsername      string     `json:"bot_username"`
	UploaderInstance string     `json:"uploader_instance,omitempty"`
	Connected        bool       `json:"connected"`
	ConnectedAt      *time.Time `json:"connected_at,omitempty"`
	Enabled          bool       `json:"enabled"`
	KeyID            int        `json:"key_id,omitempty"`
	Codes            int        `json:"codes"`
	// Membership is where forced-channel membership is checked for this
	// target: "guardian" (default) or "uploader". Always "guardian" for an
	// external bot.
	Membership string `json:"membership"`
}

func viewTarget(t store.Target) targetView {
	v := targetView{ID: t.ID, Kind: t.Kind, Label: t.Label, BotUsername: t.BotUsername, UploaderInstance: t.UploaderInstance,
		Connected: t.Connected(), ConnectedAt: t.ConnectedAt, Enabled: t.Enabled, Membership: t.Membership}
	if t.Kind == store.TargetUploader {
		v.KeyID = int(t.KeyID)
	}
	return v
}

// pairingView is what the owner's browser writes to the uploader
// (PUT /bots/<uploader>/api/guardian). It carries the secret key, so every
// response with it is no-store and it is never logged.
type pairingView struct {
	GuardianUsername string `json:"guardian_username"`
	KeyID            int    `json:"key_id"`
	Key              string `json:"key"`  // base64url, 32 bytes
	Code             string `json:"code"` // the same as one pasteable GP1.… code (a fallback for a hand-made pairing)
	// CheckLocks is what the uploader must be told along with the key: true
	// only when membership is checked in the uploader (the guardian does not).
	CheckLocks bool `json:"check_locks"`
}

func (h *Handler) pairingOf(t store.Target, k guardv1.Key) pairingView {
	p := guardv1.Pairing{Guardian: h.BotUsername, KeyID: t.KeyID, Key: k}
	return pairingView{GuardianUsername: h.BotUsername, KeyID: int(t.KeyID), Key: base64.RawURLEncoding.EncodeToString(k[:]), Code: p.Encode(), CheckLocks: t.Membership == store.MembershipUploader}
}

func (h *Handler) listTargets(w http.ResponseWriter, r *http.Request) {
	ts, err := h.Store.Targets(r.Context())
	if err != nil {
		storeErr(w, err)
		return
	}
	counts := map[int64]int{}
	if cs, _, err := h.Store.ListCodes(r.Context(), store.CodeFilter{Limit: 200}); err == nil {
		// cheap enough for a 60 MB bot: one page; exact counts come from the codes page
		for _, c := range cs {
			counts[c.TargetID]++
		}
	}
	out := make([]targetView, 0, len(ts))
	for _, t := range ts {
		v := viewTarget(t)
		v.Codes = counts[t.ID]
		out = append(out, v)
	}
	reply(w, http.StatusOK, map[string]any{"items": out, "guardian": h.BotUsername})
}

func (h *Handler) addTarget(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	var body struct {
		Kind        string `json:"kind"`
		Label       string `json:"label"`
		BotUsername string `json:"bot_username"`
		Instance    string `json:"instance"` // the uploader's platform instance id (uploader kind)
	}
	if !decode(w, r, &body) {
		return
	}
	switch body.Kind {
	case store.TargetExternal:
		t, err := h.Store.AddExternalTarget(r.Context(), body.Label, body.BotUsername)
		if err != nil {
			storeErr(w, err)
			return
		}
		reply(w, http.StatusCreated, map[string]any{"target": viewTarget(t)})
	case store.TargetUploader:
		t, err := h.Store.AddUploaderTarget(r.Context(), h.Box, body.Label, body.BotUsername, body.Instance)
		if err != nil {
			storeErr(w, err)
			return
		}
		h.sendPairing(w, r, t, http.StatusCreated)
	default:
		fail(w, http.StatusBadRequest, "invalid")
	}
}

func (h *Handler) sendPairing(w http.ResponseWriter, r *http.Request, t store.Target, code int) {
	_, key, err := h.Store.TargetKey(r.Context(), h.Box, t.ID)
	if err != nil {
		storeErr(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	reply(w, code, map[string]any{"target": viewTarget(t), "pairing": h.pairingOf(t, key)})
}

func (h *Handler) patchTarget(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var body struct {
		Label   *string `json:"label"`
		Enabled *bool   `json:"enabled"`
		// Membership: "guardian" | "uploader". The browser writes the uploader
		// first and this second (SPEC section 7, L4); see web/src/pages/bots.
		Membership *string `json:"membership"`
	}
	if !decode(w, r, &body) {
		return
	}
	if body.Membership != nil {
		if err := h.Store.SetTargetMembership(r.Context(), id, *body.Membership); err != nil {
			storeErr(w, err)
			return
		}
	}
	if body.Label != nil {
		if err := h.Store.RenameTarget(r.Context(), id, *body.Label); err != nil {
			storeErr(w, err)
			return
		}
	}
	if body.Enabled != nil {
		if err := h.Store.SetTargetEnabled(r.Context(), id, *body.Enabled); err != nil {
			storeErr(w, err)
			return
		}
	}
	t, err := h.Store.Target(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"target": viewTarget(t)})
}

func (h *Handler) deleteTarget(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.DeleteTarget(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// pairing re-issues the pairing for a target whose key has not reached the
// uploader yet (the retry). Once connected the key is not shown again: rotate.
func (h *Handler) pairing(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t, err := h.Store.Target(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	if t.Kind != store.TargetUploader {
		fail(w, http.StatusBadRequest, "invalid")
		return
	}
	if t.Connected() {
		fail(w, http.StatusConflict, "already_connected")
		return
	}
	h.sendPairing(w, r, t, http.StatusOK)
}

// rotate makes a new key; the target is "not connected" until it is delivered.
func (h *Handler) rotate(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	t, err := h.Store.RotateTarget(r.Context(), h.Box, id)
	if err != nil {
		storeErr(w, err)
		return
	}
	h.sendPairing(w, r, t, http.StatusOK)
}

// connected is called by the owner's browser once the uploader accepted the key.
func (h *Handler) connected(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.ManageTargets) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := h.Store.MarkConnected(r.Context(), id); err != nil {
		storeErr(w, err)
		return
	}
	t, err := h.Store.Target(r.Context(), id)
	if err != nil {
		storeErr(w, err)
		return
	}
	reply(w, http.StatusOK, map[string]any{"target": viewTarget(t)})
}

var _ = strings.TrimSpace
