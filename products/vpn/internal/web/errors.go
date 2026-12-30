package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Every failure answers {"error": <Persian text for the admin>, "code": <short
// stable code for the panel's own logic>} and, for a bad field, "field".
type failure struct {
	Error string `json:"error"`
	Code  string `json:"code"`
	Field string `json:"field,omitempty"`
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	panelapi.Reply(w, status, failure{Error: say(w, msg), Code: code})
}

// badField answers 400 naming the field and saying in Persian what is wrong.
func badField(w http.ResponseWriter, field, msg string) {
	panelapi.Reply(w, http.StatusBadRequest, failure{Error: say(w, msg), Code: "invalid", Field: field})
}

// Messages for the failures every handler can meet.
//
//nolint:gochecknoglobals // words read from the embedded files
var (
	msgNotFound   = lang.M("web.errors.not_found")
	msgConflict   = lang.M("web.errors.duplicate")
	msgInvalid    = lang.M("web.errors.bad_value")
	msgInternal   = lang.M("web.errors.internal")
	msgForbidden  = lang.M("web.errors.forbidden")
	msgReadOnly   = lang.M("web.errors.read_only")
	msgBadBody    = lang.M("web.errors.bad_request")
	msgNoKey      = lang.M("web.errors.no_secret_key")
	msgNotAllowed = lang.M("web.errors.above_you")
	msgOwnerFixed = lang.M("web.errors.owner")
	msgNotSelf    = lang.M("web.errors.self")
)

// require answers 403 in Persian unless the admin holds p.
func (h *Handler) require(w http.ResponseWriter, r *http.Request, p admin.Permission) bool {
	if adminOf(r).Can(p) {
		return true
	}
	fail(w, http.StatusForbidden, "forbidden", msgForbidden)
	return false
}

// decode reads the body into v (at most panelapi.MaxBody bytes, unknown
// fields refused). On failure it has already answered 400.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, panelapi.MaxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "bad_body", msgBadBody)
		return false
	}
	return true
}

// storeErr answers a store failure; the error text stays in the log.
func (h *Handler) storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found", msgNotFound)
	case errors.Is(err, store.ErrConflict):
		fail(w, http.StatusConflict, "conflict", msgConflict)
	case errors.Is(err, store.ErrInvalid), errors.Is(err, panel.ErrRejected):
		fail(w, http.StatusBadRequest, "invalid", msgInvalid)
	case errors.Is(err, secretbox.ErrNoKey):
		fail(w, http.StatusServiceUnavailable, "no_key", msgNoKey)
	default:
		h.Log.Warn("panel request failed", "err", err)
		fail(w, http.StatusInternalServerError, "internal", msgInternal)
	}
}

// audit records what the admin just did. The change has already happened, so a
// failure to write the line is logged loudly rather than undone. detail never
// holds a secret: callers pass names and counts only.
func (h *Handler) audit(r *http.Request, action, target string, detail map[string]any) {
	h.audit2(r.Context(), adminOf(r).TelegramID, action, target, detail)
}

// audit2 is audit for code that has no request (a bulk loop): same line, same rules.
func (h *Handler) audit2(ctx context.Context, actor int64, action, target string, detail map[string]any) {
	if id, ok := ctx.Value(tokenKey{}).(int64); ok { // done through an API token
		if detail == nil {
			detail = map[string]any{}
		}
		detail["token"] = id
	}
	if err := h.Store.Audit(ctx, actor, action, target, detail); err != nil {
		h.Log.Error("audit line lost", "action", action, "target", target, "err", err)
	}
}

// pathID reads the {id} path value as a positive int; on failure it has
// already answered 400.
func pathID(w http.ResponseWriter, r *http.Request) (int, bool) {
	n, err := strconv.Atoi(r.PathValue("id"))
	if err != nil || n <= 0 {
		fail(w, http.StatusBadRequest, "bad_id", lang.M("web.bad_id"))
		return 0, false
	}
	return n, true
}
