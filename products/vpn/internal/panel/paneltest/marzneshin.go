package paneltest

import (
	"encoding/json"
	"net/http"
	"sync"
	"time"
)

// Marzneshin imitates the Marzneshin API: /api/admins/token, /api/users,
// POST …/enable and …/disable, /api/system/stats/users.
type Marzneshin struct {
	bearer

	mu      sync.Mutex
	users   map[string]map[string]any
	created []map[string]any
}

// NewMarzneshin builds the imitation with one admin.
func NewMarzneshin(user, pass string) *Marzneshin {
	return &Marzneshin{bearer: newBearer(user, pass), users: map[string]map[string]any{}}
}

// IsLogin is the Gate's login matcher.
func (m *Marzneshin) IsLogin(r *http.Request) bool { return m.isLogin(r, "/api/admins/token") }

// Created returns the bodies of the create calls received.
func (m *Marzneshin) Created() []map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]map[string]any(nil), m.created...)
}

// Handler serves the API.
func (m *Marzneshin) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/admins/token", m.login)
	mux.HandleFunc("GET /api/system/stats/users", m.authed(m.stats))
	mux.HandleFunc("GET /api/users", m.authed(m.list))
	mux.HandleFunc("POST /api/users", m.authed(m.create))
	mux.HandleFunc("GET /api/users/{name}", m.authed(m.get))
	mux.HandleFunc("PUT /api/users/{name}", m.authed(m.put))
	mux.HandleFunc("POST /api/users/{name}/enable", m.authed(m.enable(true)))
	mux.HandleFunc("POST /api/users/{name}/disable", m.authed(m.enable(false)))
	mux.HandleFunc("POST /api/users/{name}/reset", m.authed(m.reset))
	mux.HandleFunc("POST /api/users/{name}/revoke_sub", m.authed(m.revoke))
	mux.HandleFunc("DELETE /api/users/{name}", m.authed(m.remove))
	marzneshinInventory(mux, m.authed)
	return mux
}

func (m *Marzneshin) stats(w http.ResponseWriter, _ *http.Request) {
	m.mu.Lock()
	n := 0
	for _, u := range m.users {
		if u["enabled"] == true {
			n++
		}
	}
	m.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"total": len(m.users), "active": n})
}

// view adds what the real API derives: expired and the naive-UTC date.
func (m *Marzneshin) view(u map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range u {
		out[k] = v
	}
	out["expired"] = false
	if s, _ := u["expire_date"].(string); s != "" {
		t, err := time.Parse(time.RFC3339, s)
		if err == nil {
			out["expire_date"] = t.UTC().Format("2006-01-02T15:04:05")
			out["expired"] = !time.Now().Before(t)
		}
	}
	out["data_limit_reached"] = false
	out["subscription_url"] = "/sub/" + u["username"].(string) + revSuffix(u) + "/key"
	return out
}

func (m *Marzneshin) create(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		http.Error(w, "bad json", http.StatusUnprocessableEntity)
		return
	}
	name, _ := body["username"].(string)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.created = append(m.created, body)
	if _, dup := m.users[name]; dup {
		http.Error(w, `{"detail":"User already exists"}`, http.StatusConflict)
		return
	}
	body["enabled"], body["used_traffic"] = true, 0
	m.users[name] = body
	writeJSON(w, http.StatusOK, m.view(body))
}

func (m *Marzneshin) find(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	u, ok := m.users[r.PathValue("name")]
	if !ok {
		http.Error(w, `{"detail":"User not found"}`, http.StatusNotFound)
	}
	return u, ok
}

func (m *Marzneshin) get(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.find(w, r); ok {
		writeJSON(w, http.StatusOK, m.view(u))
	}
}

func (m *Marzneshin) put(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.find(w, r); ok {
		for k, v := range body {
			u[k] = v
		}
		writeJSON(w, http.StatusOK, m.view(u))
	}
}

func (m *Marzneshin) enable(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if u, ok := m.find(w, r); ok {
			u["enabled"] = on
			writeJSON(w, http.StatusOK, m.view(u))
		}
	}
}

func (m *Marzneshin) reset(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.find(w, r); ok {
		u["used_traffic"] = 0
		writeJSON(w, http.StatusOK, m.view(u))
	}
}

// Use sets an account's used traffic, as a customer using the VPN would.
func (m *Marzneshin) Use(name string, bytes int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.users[name]; ok {
		u["used_traffic"] = bytes
	}
}

func (m *Marzneshin) remove(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.find(w, r); ok {
		delete(m.users, r.PathValue("name"))
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

// list answers /api/users?page=&size= with items and the page count.
func (m *Marzneshin) list(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	names := sortedKeys(m.users)
	page, size := max(intQuery(r, "page", 1), 1), max(intQuery(r, "size", len(names)), 1)
	items := []map[string]any{}
	for i := (page - 1) * size; i < len(names) && i < page*size; i++ {
		items = append(items, m.view(m.users[names[i]]))
	}
	pages := (len(names) + size - 1) / size
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(names), "page": page, "size": size, "pages": pages})
}

func (m *Marzneshin) revoke(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.find(w, r); ok {
		bumpRev(u)
		writeJSON(w, http.StatusOK, m.view(u))
	}
}

// SetOnline sets the account's online_at, as a connected customer would.
func (m *Marzneshin) SetOnline(name string, at time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u, ok := m.users[name]; ok {
		u["online_at"] = at.UTC().Format("2006-01-02T15:04:05")
	}
}

// Account returns a copy of the stored account (what the panel holds).
func (m *Marzneshin) Account(name string) map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]any{}
	for k, v := range m.users[name] {
		out[k] = v
	}
	return out
}
