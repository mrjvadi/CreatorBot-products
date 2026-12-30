package web

import (
	"net/http"

	"github.com/mrjvadi/products/uploader/internal/switches"
)

// The switches at the panel's door. A switched-off capability takes no new
// action; what it holds can still be read and removed.

const featureOffMessage = "This feature is switched off"

// switchedOn reads one switch; a store that keeps none has everything on.
func (h *Handler) switchedOn(r *http.Request, key string) bool {
	reader, ok := storeAs[switches.Reader](h)
	return !ok || switches.On(r.Context(), reader, h.log, key)
}

// routeOff is whether this request is a write to a switched-off capability.
func (h *Handler) routeOff(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodDelete:
		return false
	}
	_, pattern := h.mux.Handler(r)
	key := switches.FeatureOf("route:" + pattern)
	return key != "" && !h.switchedOn(r, key)
}

// refuseOff answers 409 and is true when the request sets something whose
// switch is off.
func (h *Handler) refuseOff(w http.ResponseWriter, r *http.Request, key string, setting bool) bool {
	if !setting || h.switchedOn(r, key) {
		return false
	}
	fail(w, http.StatusConflict, featureOffMessage)
	return true
}
