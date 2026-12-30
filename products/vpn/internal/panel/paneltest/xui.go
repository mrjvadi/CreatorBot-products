package paneltest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// XUI imitates 3x-ui: cookie sessions from /login, one inbound (id 1) holding
// clients inside its settings string, failures as {"success":false}, and 404
// for a request without a session.
type XUI struct {
	user, pass string
	// Token, when set, is accepted as "Authorization: Bearer <Token>" like a
	// 3x-ui API token; a session cookie still works.
	Token string
	// BasePath, when set (e.g. "/SECRETPATH"), is the only prefix that answers.
	BasePath string
	// Modern drops the classic addClient/updateClient routes for the newer
	// /panel/api/clients/… ones and sends inbound settings as objects.
	Modern bool
	// NoInbounds makes the list empty.
	NoInbounds bool
	// Sub says how the subscription and share-link routes answer.
	Sub XUISub
	// Count is how many inbounds the panel has (ids 1..Count); 0 is one.
	Count int
	// Partial makes an add to several inbounds attach the first only and then
	// report failure, like a node that did not answer.
	Partial bool

	mu       sync.Mutex
	sessions map[string]bool
	clients  []map[string]any
	up       map[string]int64
	Updates  []map[string]any // updateClient bodies received
	in       map[string][]int // the inbounds of each client; absent: inbound 1
	ips      map[string][]string
	last     map[string]int64
}

// XUISub imitates defaultSettings and clients/links. The zero value is a panel
// that has neither route (404), like the oldest ones.
type XUISub struct {
	Settings  bool // /panel/api/setting/defaultSettings answers
	OldRoute  bool // only /panel/setting/defaultSettings answers
	Forbidden bool // both routes answer 403, as to a non-admin token
	Enable    bool
	URI       string // "": composed from the request's host, as the panel does
	Links     []string
	LinksText bool // the links come as one newline-separated string
	asked     int
}

// Asked is how often the settings were requested.
func (x *XUI) Asked() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.Sub.asked
}

func (x *XUI) settings(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.Sub.asked++
	uri := x.Sub.URI
	if uri == "" {
		uri = "http://" + r.Host + "/sub/"
	}
	reply(w, true, "", map[string]any{"subEnable": x.Sub.Enable, "subURI": uri})
}

func (x *XUI) links(w http.ResponseWriter, _ *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.Sub.LinksText {
		reply(w, true, "", strings.Join(x.Sub.Links, "\n"))
		return
	}
	reply(w, true, "", x.Sub.Links)
}

func forbidden(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }

func (x *XUI) subRoutes(mux *http.ServeMux) {
	switch {
	case x.Sub.Forbidden:
		mux.HandleFunc("POST /panel/api/setting/defaultSettings", x.session(forbidden))
		mux.HandleFunc("GET /panel/api/clients/links/{email}", x.session(forbidden))
		return
	case x.Sub.OldRoute:
		mux.HandleFunc("POST /panel/setting/defaultSettings", x.session(x.settings))
	case x.Sub.Settings:
		mux.HandleFunc("POST /panel/api/setting/defaultSettings", x.session(x.settings))
	}
	if x.Sub.Links != nil {
		mux.HandleFunc("GET /panel/api/clients/links/{email}", x.session(x.links))
	}
}

// NewXUI builds the imitation with one admin.
func NewXUI(user, pass string) *XUI {
	return &XUI{user: user, pass: pass, sessions: map[string]bool{}, up: map[string]int64{}, in: map[string][]int{}, ips: map[string][]string{}, last: map[string]int64{}}
}

// IsLogin is the Gate's login matcher.
func (x *XUI) IsLogin(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/login") }

// Handler serves the API.
func (x *XUI) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", x.login)
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>login</html>")) })
	mux.HandleFunc("GET /panel/api/inbounds/list", x.session(x.list))
	if x.Modern {
		mux.HandleFunc("POST /panel/api/clients/add", x.session(x.modernAdd))
		mux.HandleFunc("POST /panel/api/clients/{a}/{b}", x.session(x.clientAction))
		mux.HandleFunc("GET /panel/api/clients/list/paged", x.session(func(w http.ResponseWriter, _ *http.Request) {
			reply(w, true, "", map[string]any{"items": []any{}})
		}))
	} else {
		mux.HandleFunc("POST /panel/api/inbounds/addClient", x.session(x.add))
		mux.HandleFunc("POST /panel/api/inbounds/updateClient/{key}", x.session(x.update))
		mux.HandleFunc("POST /panel/api/inbounds/{id}/delClientByEmail/{email}", x.session(x.del))
	}
	mux.HandleFunc("POST /panel/api/inbounds/{id}/resetClientTraffic/{email}", x.session(x.resetTraffic))
	mux.HandleFunc("POST /panel/api/inbounds/clientIps/{email}", x.session(x.clientIPs))
	mux.HandleFunc("POST /panel/api/inbounds/clearClientIps/{email}", x.session(x.clearIPs))
	x.subRoutes(mux)
	if x.BasePath == "" {
		return mux
	}
	return http.StripPrefix(strings.TrimRight(x.BasePath, "/"), mux)
}

func reply(w http.ResponseWriter, ok bool, msg string, obj any) {
	writeJSON(w, http.StatusOK, map[string]any{"success": ok, "msg": msg, "obj": obj})
}

func (x *XUI) login(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("username") != x.user || r.FormValue("password") != x.pass {
		reply(w, false, "wrong username or password", nil)
		return
	}
	x.mu.Lock()
	sid := fmt.Sprintf("sess-%d-secret", len(x.sessions)+1)
	x.sessions[sid] = true
	x.mu.Unlock()
	http.SetCookie(w, &http.Cookie{Name: "3x-ui", Value: sid, Path: "/"})
	reply(w, true, "ok", nil)
}

func (x *XUI) session(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie("3x-ui")
		x.mu.Lock()
		ok := err == nil && x.sessions[c.Value]
		x.mu.Unlock()
		if x.Token != "" && r.Header.Get("Authorization") == "Bearer "+x.Token {
			ok = true
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		h(w, r)
	}
}

func (x *XUI) list(w http.ResponseWriter, _ *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.NoInbounds {
		reply(w, true, "", []map[string]any{})
		return
	}
	out := []map[string]any{}
	for id := 1; id <= max(x.Count, 1); id++ {
		out = append(out, x.inbound(id))
	}
	reply(w, true, "", out)
}

func (x *XUI) inbound(id int) map[string]any {
	clients, stats := []map[string]any{}, []map[string]any{}
	for _, c := range x.clients {
		email := c["email"].(string)
		if !slices.Contains(x.inboundsOf(email), id) {
			continue
		}
		clients = append(clients, c)
		if x.inboundsOf(email)[0] == id { // the traffic row is filed once
			stats = append(stats, map[string]any{"email": email, "enable": c["enable"], "up": x.up[email], "down": 0, "lastOnline": x.last[email]})
		}
	}
	var settings any = map[string]any{"clients": clients}
	var stream any = map[string]any{"network": "tcp", "security": "reality"}
	if !x.Modern {
		raw, _ := json.Marshal(settings)
		settings = string(raw)
		raw, _ = json.Marshal(stream)
		stream = string(raw)
	}
	return map[string]any{"id": id, "remark": "main", "protocol": "vless", "port": 442 + id, "enable": true,
		"settings": settings, "streamSettings": stream, "clientStats": stats}
}

func (x *XUI) inboundsOf(email string) []int {
	if in, ok := x.in[email]; ok {
		return in
	}
	return []int{1}
}

// Inbounds are the inbounds a client is in; none when there is no such client.
func (x *XUI) Inbounds(email string) []int {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, c := range x.clients {
		if c["email"] == email {
			return slices.Clone(x.inboundsOf(email))
		}
	}
	return nil
}

// Detach takes a client out of all but the inbounds named.
func (x *XUI) Detach(email string, keep ...int) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.in[email] = keep
}

// clientAction routes update/{email}, del/{email} and {email}/attach.
func (x *XUI) clientAction(w http.ResponseWriter, r *http.Request) {
	a, b := r.PathValue("a"), r.PathValue("b")
	switch {
	case a == "update":
		r.SetPathValue("email", b)
		x.modernUpdate(w, r)
	case a == "del":
		r.SetPathValue("email", b)
		x.modernDel(w, r)
	case b == "attach":
		r.SetPathValue("email", a)
		x.attach(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (x *XUI) attach(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InboundIDs []int `json:"inboundIds"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil {
		reply(w, false, "bad body", nil)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	email := r.PathValue("email")
	x.in[email] = append(slices.Clone(x.inboundsOf(email)), body.InboundIDs...)
	reply(w, true, "attached", nil)
}

func clientsOf(r *http.Request) (map[string]any, int, bool) {
	var body struct {
		ID       int    `json:"id"`
		Settings string `json:"settings"`
	}
	var s struct {
		Clients []map[string]any `json:"clients"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || body.ID < 1 ||
		json.Unmarshal([]byte(body.Settings), &s) != nil || len(s.Clients) != 1 {
		return nil, 0, false
	}
	return s.Clients[0], body.ID, true
}

func (x *XUI) add(w http.ResponseWriter, r *http.Request) {
	c, inbound, ok := clientsOf(r)
	if !ok {
		reply(w, false, "bad settings", nil)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, have := range x.clients {
		if have["email"] == c["email"] {
			reply(w, false, "Duplicate email: "+c["email"].(string), nil)
			return
		}
	}
	x.clients = append(x.clients, c)
	email, _ := c["email"].(string)
	x.in[email] = []int{inbound}
	reply(w, true, "Client added", nil)
}

func (x *XUI) update(w http.ResponseWriter, r *http.Request) {
	c, _, ok := clientsOf(r)
	if !ok {
		reply(w, false, "bad settings", nil)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.Updates = append(x.Updates, c)
	for i, have := range x.clients {
		if have["id"] == r.PathValue("key") {
			x.clients[i] = c
			reply(w, true, "Client updated", nil)
			return
		}
	}
	reply(w, false, "Client not found", nil)
}

func (x *XUI) resetTraffic(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, have := range x.clients {
		if have["email"] == r.PathValue("email") {
			x.up[r.PathValue("email")] = 0
			reply(w, true, "Traffic reset", nil)
			return
		}
	}
	reply(w, false, "Client not found", nil)
}

// Use sets a client's used traffic, as a customer using the VPN would.
func (x *XUI) Use(name string, bytes int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.up[name] = bytes
}

func (x *XUI) del(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	for i, have := range x.clients {
		if have["email"] == r.PathValue("email") {
			x.clients = append(x.clients[:i], x.clients[i+1:]...)
			reply(w, true, "Client deleted", nil)
			return
		}
	}
	reply(w, false, "Client not found", nil)
}

func (x *XUI) modernAdd(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Client     map[string]any `json:"client"`
		InboundIDs []int          `json:"inboundIds"`
	}
	if json.NewDecoder(r.Body).Decode(&body) != nil || len(body.InboundIDs) == 0 || body.Client["email"] == nil {
		reply(w, false, "bad body", nil)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, have := range x.clients {
		if have["email"] == body.Client["email"] {
			reply(w, false, "Duplicate email", nil)
			return
		}
	}
	x.clients = append(x.clients, body.Client)
	email, _ := body.Client["email"].(string)
	x.in[email] = body.InboundIDs
	if x.Partial && len(body.InboundIDs) > 1 {
		x.in[email] = body.InboundIDs[:1]
		reply(w, false, "node did not answer", nil)
		return
	}
	reply(w, true, "Client added", nil)
}

func (x *XUI) modernUpdate(w http.ResponseWriter, r *http.Request) {
	var c map[string]any
	if json.NewDecoder(r.Body).Decode(&c) != nil {
		reply(w, false, "bad body", nil)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	x.Updates = append(x.Updates, c)
	for i, have := range x.clients {
		if have["email"] == r.PathValue("email") {
			x.clients[i] = c
			reply(w, true, "Client updated", nil)
			return
		}
	}
	reply(w, false, "Client not found", nil)
}

func (x *XUI) modernDel(w http.ResponseWriter, r *http.Request) {
	r.SetPathValue("id", "1")
	x.del(w, r)
}

// SetIPs sets the addresses 3x-ui has recorded for a client.
func (x *XUI) SetIPs(email string, ips ...string) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.ips[email] = ips
}

// SetLastOnline sets a client's lastOnline (unix milliseconds).
func (x *XUI) SetLastOnline(email string, ms int64) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.last[email] = ms
}

// IPsOf returns what is recorded now.
func (x *XUI) IPsOf(email string) []string {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]string(nil), x.ips[email]...)
}

// Client returns a copy of the stored client of an e-mail.
func (x *XUI) Client(email string) map[string]any {
	x.mu.Lock()
	defer x.mu.Unlock()
	for _, c := range x.clients {
		if c["email"] == email {
			out := map[string]any{}
			for k, v := range c {
				out[k] = v
			}
			return out
		}
	}
	return nil
}

// clientIPs answers like 3x-ui: the recorded addresses as a JSON string, or
// the words "No IP Record".
func (x *XUI) clientIPs(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	list := x.ips[r.PathValue("email")]
	if len(list) == 0 {
		reply(w, true, "", "No IP Record")
		return
	}
	raw, _ := json.Marshal(list)
	reply(w, true, "", string(raw))
}

func (x *XUI) clearIPs(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	delete(x.ips, r.PathValue("email"))
	reply(w, true, "Log cleared", nil)
}
