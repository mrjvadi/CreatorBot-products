package paneltest

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Family imitates the Marzban-family API (Marzban and PasarGuard): form login
// at /api/admin/token, bearer tokens, /api/user/{name}, /api/system.
type Family struct {
	// Pasarguard switches the PasarGuard differences on: ISO expiry in
	// replies, PUT …/disabled, active_users in /api/system.
	Pasarguard bool

	bearer

	mu      sync.Mutex
	users   map[string]map[string]any
	created []map[string]any
}

// NewFamily builds the imitation with one admin.
func NewFamily(pasarguard bool, user, pass string) *Family {
	return &Family{Pasarguard: pasarguard, bearer: newBearer(user, pass), users: map[string]map[string]any{}}
}

// IsLogin is the Gate's login matcher.
func (f *Family) IsLogin(r *http.Request) bool { return f.isLogin(r, "/api/admin/token") }

// Created returns the bodies of the create calls received.
func (f *Family) Created() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.created...)
}

// Handler serves the API.
func (f *Family) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/admin/token", f.login)
	mux.HandleFunc("GET /api/system", f.authed(f.system))
	mux.HandleFunc("GET /api/users", f.authed(f.list))
	mux.HandleFunc("POST /api/user", f.authed(f.create))
	mux.HandleFunc("GET /api/user/{name}", f.authed(f.get))
	mux.HandleFunc("PUT /api/user/{name}", f.authed(f.put))
	mux.HandleFunc("PUT /api/user/{name}/disabled", f.authed(f.disabled))
	mux.HandleFunc("POST /api/user/{name}/reset", f.authed(f.reset))
	mux.HandleFunc("POST /api/user/{name}/revoke_sub", f.authed(f.revoke))
	mux.HandleFunc("DELETE /api/user/{name}", f.authed(f.remove))
	if f.Pasarguard {
		pasarguardInventory(mux, f.authed)
	} else {
		marzbanInventory(mux, f.authed)
	}
	return mux
}

func (f *Family) system(w http.ResponseWriter, _ *http.Request) {
	f.mu.Lock()
	n := 0
	for _, u := range f.users {
		if u["status"] != "disabled" {
			n++
		}
	}
	f.mu.Unlock()
	key := "users_active"
	if f.Pasarguard {
		key = "active_users"
	}
	writeJSON(w, http.StatusOK, map[string]any{key: n, "version": "x"})
}

func (f *Family) view(u map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range u {
		out[k] = v
	}
	if lim, _ := u["data_limit"].(float64); lim == 0 {
		out["data_limit"] = nil
	}
	exp, _ := u["expire"].(float64)
	switch {
	case exp == 0:
		out["expire"] = nil
	case f.Pasarguard:
		out["expire"] = time.Unix(int64(exp), 0).UTC().Format(time.RFC3339)
	}
	out["subscription_url"] = "/sub/" + u["username"].(string) + revSuffix(u)
	out["links"] = []string{"vless://" + u["username"].(string)}
	return out
}

func (f *Family) create(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, "bad json", http.StatusUnprocessableEntity)
		return
	}
	name, _ := body["username"].(string)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.created = append(f.created, body)
	if _, dup := f.users[name]; dup {
		http.Error(w, `{"detail":"User already exists"}`, http.StatusConflict)
		return
	}
	body["used_traffic"] = 0
	f.users[name] = body
	writeJSON(w, http.StatusCreated, f.view(body))
}

func (f *Family) find(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	u, ok := f.users[r.PathValue("name")]
	if !ok {
		http.Error(w, `{"detail":"User not found"}`, http.StatusNotFound)
	}
	return u, ok
}

func (f *Family) get(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.find(w, r); ok {
		writeJSON(w, http.StatusOK, f.view(u))
	}
}

func (f *Family) put(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.find(w, r); ok {
		for k, v := range body {
			u[k] = v
		}
		writeJSON(w, http.StatusOK, f.view(u))
	}
}

func (f *Family) disabled(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Disabled bool `json:"disabled"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.find(w, r); ok {
		u["status"] = map[bool]string{true: "disabled", false: "active"}[body.Disabled]
		writeJSON(w, http.StatusOK, f.view(u))
	}
}

func (f *Family) reset(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.find(w, r); ok {
		u["used_traffic"] = 0
		writeJSON(w, http.StatusOK, f.view(u))
	}
}

// Use adds traffic to an account, as a customer using the VPN would.
func (f *Family) Use(name string, bytes int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.users[name]; ok {
		u["used_traffic"] = bytes
	}
}

func (f *Family) remove(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.find(w, r); ok {
		delete(f.users, r.PathValue("name"))
		w.WriteHeader(http.StatusNoContent)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// list answers /api/users?offset=&limit= like Marzban and PasarGuard.
func (f *Family) list(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	names := sortedKeys(f.users)
	offset, limit := intQuery(r, "offset", 0), intQuery(r, "limit", len(names))
	page := []map[string]any{}
	for i := offset; i < len(names) && i < offset+limit; i++ {
		page = append(page, f.view(f.users[names[i]]))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": page, "total": len(names)})
}

func sortedKeys(m map[string]map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func intQuery(r *http.Request, name string, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 0 {
		return def
	}
	return n
}

func (f *Family) revoke(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.find(w, r); ok {
		bumpRev(u)
		writeJSON(w, http.StatusOK, f.view(u))
	}
}

// SetOnline sets the account's online_at, as a connected customer would.
func (f *Family) SetOnline(name string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if u, ok := f.users[name]; ok {
		u["online_at"] = at.UTC().Format("2006-01-02T15:04:05")
	}
}

// Account returns a copy of the stored account (what the panel holds).
func (f *Family) Account(name string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]any{}
	for k, v := range f.users[name] {
		out[k] = v
	}
	return out
}

func bumpRev(u map[string]any) {
	n, _ := u["_rev"].(int)
	u["_rev"] = n + 1
}

func revSuffix(u map[string]any) string {
	if n, _ := u["_rev"].(int); n > 0 {
		return "-r" + strconv.Itoa(n)
	}
	return ""
}
