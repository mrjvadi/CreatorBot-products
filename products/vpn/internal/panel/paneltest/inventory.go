package paneltest

import (
	"net/http"
	"strconv"
)

// The imitated panels list what they can sell. None of them serves a host
// route: the product keeps hosts itself and must never ask a panel for them.

func pageOf[T any](w http.ResponseWriter, r *http.Request, all []T) {
	size, _ := strconv.Atoi(r.URL.Query().Get("size"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, page = max(size, 1), max(page, 1)
	from := min((page-1)*size, len(all))
	writeJSON(w, http.StatusOK, map[string]any{"items": all[from:min(from+size, len(all))], "pages": (len(all) + size - 1) / size})
}

// marzbanInventory serves GET /api/inbounds.
func marzbanInventory(mux *http.ServeMux, authed func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/inbounds", authed(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{
			"vless": []map[string]any{{"tag": "REALITY", "protocol": "vless", "network": "tcp", "tls": "reality", "port": 443},
				{"tag": "WS", "protocol": "vless", "network": "ws", "tls": "none", "port": "8080"}},
			"trojan": []map[string]any{{"tag": "TROJAN", "protocol": "trojan", "network": "tcp", "tls": "tls", "port": 2053}},
		})
	}))
}

// pasarguardInventory serves GET /api/groups and /api/cores.
func pasarguardInventory(mux *http.ServeMux, authed func(http.HandlerFunc) http.HandlerFunc) {
	groups := []map[string]any{{"id": 1, "name": "DE", "inbound_tags": []string{"REALITY", "WS"}, "is_disabled": false},
		{"id": 2, "name": "NL", "inbound_tags": []string{"TROJAN"}, "is_disabled": false},
		{"id": 3, "name": "off", "inbound_tags": []string{}, "is_disabled": true}}
	mux.HandleFunc("GET /api/groups", authed(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"groups": groups, "total": len(groups)})
	}))
	mux.HandleFunc("GET /api/cores", authed(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"count": 1, "cores": []map[string]any{{"id": 1, "config": map[string]any{"inbounds": []map[string]any{
			{"tag": "REALITY", "protocol": "vless", "port": 443, "streamSettings": map[string]any{"network": "tcp", "security": "reality",
				"realitySettings": map[string]any{"serverNames": []string{"www.example.com"}}}},
			{"tag": "WS", "protocol": "vless", "port": "8080", "streamSettings": map[string]any{"network": "ws", "security": "none",
				"wsSettings": map[string]any{"path": "/ws"}}},
			{"tag": "TROJAN", "protocol": "trojan", "port": 2053, "streamSettings": map[string]any{"network": "tcp", "security": "tls"}},
		}}}}})
	}))
}

// marzneshinInventory serves the services and their inbounds.
func marzneshinInventory(mux *http.ServeMux, authed func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/services", authed(func(w http.ResponseWriter, r *http.Request) {
		pageOf(w, r, []map[string]any{{"id": 1, "name": "DE"}, {"id": 2, "name": "NL"}})
	}))
	mux.HandleFunc("GET /api/services/{id}/inbounds", authed(func(w http.ResponseWriter, r *http.Request) {
		// the same inbound on two nodes
		pageOf(w, r, []map[string]any{
			{"id": 5, "tag": "REALITY", "protocol": "vless", "config": `{"network":"tcp","tls":"reality","port":443}`},
			{"id": 6, "tag": "REALITY", "protocol": "vless", "config": `{"network":"tcp","tls":"reality","port":443}`}})
	}))
}
