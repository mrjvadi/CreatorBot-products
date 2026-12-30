package paneltest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
)

// Hiddify imitates the Hiddify v2 admin API under /<proxy path>: an API key
// header, users addressed by uuid, a list that answers 404 when empty.
type Hiddify struct {
	Prefix string // e.g. "/ADMINPATH"
	Key    string

	mu    sync.Mutex
	users map[string]map[string]any
	n     int
}

// NewHiddify builds the imitation.
func NewHiddify(prefix, key string) *Hiddify {
	return &Hiddify{Prefix: prefix, Key: key, users: map[string]map[string]any{}}
}

// Handler serves the API.
func (h *Hiddify) Handler() http.Handler {
	mux := http.NewServeMux()
	p := h.Prefix + "/api/v2/admin/"
	mux.HandleFunc("GET "+p+"me/", h.keyed(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"name": "admin"})
	}))
	mux.HandleFunc("GET "+p+"user/", h.keyed(h.list))
	mux.HandleFunc("POST "+p+"user/", h.keyed(h.create))
	mux.HandleFunc("PATCH "+p+"user/{uuid}/", h.keyed(h.patch))
	mux.HandleFunc("DELETE "+p+"user/{uuid}/", h.keyed(h.remove))
	return mux
}

func (h *Hiddify) keyed(f http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Hiddify-API-Key") != h.Key {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		f(w, r)
	}
}

func (h *Hiddify) list(w http.ResponseWriter, _ *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.users) == 0 {
		http.Error(w, `{"message":"You have no user"}`, http.StatusNotFound)
		return
	}
	out := []map[string]any{}
	for _, u := range h.users {
		out = append(out, u)
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Hiddify) create(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.n++
	body["uuid"] = fmt.Sprintf("00000000-0000-4000-8000-%012d", h.n)
	body["current_usage_GB"] = 0.0
	h.users[body["uuid"].(string)] = body
	writeJSON(w, http.StatusOK, body)
}

func (h *Hiddify) patch(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	h.mu.Lock()
	defer h.mu.Unlock()
	u, ok := h.users[r.PathValue("uuid")]
	if !ok {
		http.Error(w, `{"message":"User not found"}`, http.StatusNotFound)
		return
	}
	for k, v := range body {
		u[k] = v
	}
	writeJSON(w, http.StatusOK, u)
}

// Use sets an account's used traffic, as a customer using the VPN would.
func (h *Hiddify) Use(name string, bytes int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, u := range h.users {
		if u["name"] == name {
			u["current_usage_GB"] = float64(bytes) / float64(1<<30)
		}
	}
}

func (h *Hiddify) remove(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, ok := h.users[r.PathValue("uuid")]; !ok {
		http.Error(w, `{"message":"User not found"}`, http.StatusNotFound)
		return
	}
	delete(h.users, r.PathValue("uuid"))
	writeJSON(w, http.StatusOK, map[string]any{"status": 200, "msg": "ok"})
}
