package pvme

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// API serves the Mini App owner console + customer own-chat view.
// Auth: X-Init-Data validated with bot token. Demo auth and simulated
// routes exist only in a demo build (-tags demo) with PVME_DEMO=1.
// Owner-only routes fail closed.
type API struct {
	Store    *Store
	BotToken string
}

func (a *API) userID(r *http.Request) (int64, bool) {
	if id, ok := demoUserID(r); ok {
		return id, true
	}
	id, err := ValidateInitData(r.Header.Get("X-Init-Data"), a.BotToken, 24*time.Hour, time.Now())
	return id, err == nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (a *API) requireOwner(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := a.userID(r)
	if !ok || id != a.Store.OwnerID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "owner only"})
		return 0, false
	}
	return id, true
}
func (a *API) requireAdmin(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := a.userID(r)
	if !ok || !a.Store.IsAdmin(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admin only"})
		return 0, false
	}
	return id, true
}

func decode(r *http.Request, v any) bool {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v) == nil
}

func (a *API) Handler(web http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/me", func(w http.ResponseWriter, r *http.Request) {
		id, ok := a.userID(r)
		if !ok {
			writeJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		st := a.Store.Settings()
		if id != a.Store.OwnerID {
			st = Settings{WelcomeFA: st.WelcomeFA, WelcomeEN: st.WelcomeEN,
				Buttons: st.Buttons, ForcedChannels: st.ForcedChannels, RelayOpen: st.RelayOpen}
		}
		writeJSON(w, 200, map[string]any{"user_id": id, "is_owner": id == a.Store.OwnerID,
			"is_admin": a.Store.IsAdmin(id), "settings": st})
	})
	mux.HandleFunc("GET /api/chats", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.requireAdmin(w, r); !ok {
			return
		}
		writeJSON(w, 200, a.Store.Chats(r.URL.Query().Get("filter"), r.URL.Query().Get("q")))
	})
	mux.HandleFunc("GET /api/thread", func(w http.ResponseWriter, r *http.Request) {
		id, ok := a.userID(r)
		if !ok {
			writeJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		cid, _ := strconv.ParseInt(r.URL.Query().Get("customer"), 10, 64)
		if cid == 0 {
			cid = id // customer own chat
		}
		msgs, err := a.Store.Thread(id, cid)
		if err != nil {
			writeJSON(w, 403, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, msgs)
	})
	mux.HandleFunc("POST /api/send", func(w http.ResponseWriter, r *http.Request) {
		id, ok := a.userID(r)
		if !ok {
			writeJSON(w, 401, map[string]string{"error": "unauthorized"})
			return
		}
		var body struct {
			Customer  int64  `json:"customer"`
			Text      string `json:"text"`
			MediaKind string `json:"media_kind"`
			MediaID   string `json:"media_id"`
			ReplyTo   int64  `json:"reply_to"`
		}
		if !decode(r, &body) {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		var m *Message
		var err error
		if a.Store.IsAdmin(id) {
			m, err = a.Store.OwnerMessage(body.Customer, body.Text, body.MediaKind, body.MediaID, body.ReplyTo)
		} else {
			m, err = a.Store.CustomerMessage(id, body.Text, body.MediaKind, body.MediaID, body.ReplyTo)
		}
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, m)
	})
	// Admin: report, settings (texts/buttons/forced membership), forward,
	// broadcast, block/mute/pin/note/labels, edit/delete/react.
	mux.HandleFunc("GET /api/admin/report", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.requireAdmin(w, r); !ok {
			return
		}
		writeJSON(w, 200, a.Store.Report())
	})
	mux.HandleFunc("POST /api/admin/settings", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.requireOwner(w, r); !ok {
			return
		}
		var st Settings
		if !decode(r, &st) {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		out := a.Store.SetSettings(st)
		if id, ok := a.userID(r); ok {
			a.Store.Audit(id, "settings", 0, "")
		}
		writeJSON(w, 200, out)
	})
	mux.HandleFunc("POST /api/admin/action", func(w http.ResponseWriter, r *http.Request) {
		actor, ok := a.requireAdmin(w, r)
		if !ok {
			return
		}
		var body struct {
			Action   string `json:"action"`
			Customer int64  `json:"customer"`
			MsgID    int64  `json:"msg_id"`
			Text     string `json:"text"`
			Label    string `json:"label"`
			Value    bool   `json:"value"`
			Until    int64  `json:"until"`
		}
		if !decode(r, &body) {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		if actor != a.Store.OwnerID && (body.Action == "broadcast_delete" || body.Action == "set_admin" || body.Action == "broadcast" || body.Action == "broadcast_forward" || body.Action == "broadcast_pin" || body.Action == "broadcast_segment" || body.Action == "schedule_broadcast" || body.Action == "run_due" || body.Action == "forward" || body.Action == "membership") {
			writeJSON(w, 403, map[string]string{"error": "owner only"})
			return
		}
		var err error
		var out any = map[string]bool{"ok": true}
		switch body.Action {
		case "ban":
			a.Store.SetBan(body.Customer, body.Value)
		case "mute":
			a.Store.SetMute(body.Customer, body.Until)
		case "pin":
			a.Store.SetPin(body.Customer, body.Value)
		case "note":
			a.Store.SetNote(body.Customer, body.Text)
		case "label_add":
			a.Store.AddLabel(body.Customer, body.Label)
		case "label_remove":
			a.Store.RemoveLabel(body.Customer, body.Label)
		case "edit":
			err = a.Store.Edit(body.MsgID, actor, body.Text)
		case "delete":
			err = a.Store.Delete(body.MsgID, actor)
		case "react":
			err = a.Store.React(body.MsgID, actor, body.Text)
		case "forward":
			var m *Message
			m, err = a.Store.Forward(body.MsgID, body.Customer)
			out = m
		case "broadcast":
			var n int
			n, err = a.Store.Broadcast(body.Text)
			out = map[string]int{"delivered": n}
		case "broadcast_forward":
			var n int
			n, err = a.Store.BroadcastForward(body.MsgID)
			out = map[string]int{"delivered": n}
		case "broadcast_pin":
			var n int
			n, err = a.Store.BroadcastPin(body.Text, body.Value)
			out = map[string]int{"delivered": n}
		case "broadcast_delete":
			var n int
			n, err = a.Store.BroadcastDelete(body.Text)
			out = map[string]int{"deleted": n}
		case "membership":
			a.Store.SetMembership(body.Customer, body.Value)
		case "warn":
			out = map[string]int{"warns": a.Store.Warn(body.Customer)}
		case "broadcast_segment":
			var n int
			n, err = a.Store.BroadcastSegment(body.Label, body.Text)
			out = map[string]int{"delivered": n}
		case "schedule_broadcast":
			out = a.Store.ScheduleBroadcast(body.Until, body.Text)
		case "run_due":
			out = map[string]int{"delivered": a.Store.RunDueBroadcasts()}
		case "set_admin":
			a.Store.SetAdmin(body.Customer, body.Value)
		default:
			err = ErrNotFound
		}
		if err != nil {
			a.Store.RecordError(err)
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		if id, ok := a.userID(r); ok {
			a.Store.Audit(id, body.Action, body.Customer, body.Text)
		}
		writeJSON(w, 200, out)
	})
	mux.HandleFunc("GET /api/admin/audit", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.requireOwner(w, r); !ok {
			return
		}
		writeJSON(w, 200, a.Store.AuditLog())
	})
	mux.HandleFunc("GET /api/admin/backup", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := a.requireOwner(w, r); !ok {
			return
		}
		data, err := a.Store.Backup()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": err.Error()})
			return
		}
		if id, ok := a.userID(r); ok {
			a.Store.Audit(id, "backup", 0, "")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(data)
	})
	registerDemoRoutes(a, mux)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	mux.Handle("/", web)
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline' https://telegram.org; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}
