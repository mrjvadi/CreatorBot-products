//go:build demo

package pvme

import (
	"net/http"
	"os"
	"strconv"
)

// Demo auth/routes: demo build tag only, explicit PVME_DEMO=1, and the
// process refuses a real bot token / non-loopback address in main.
func demoEnabled() bool { return os.Getenv("PVME_DEMO") == "1" }

func demoUserID(r *http.Request) (int64, bool) {
	if !demoEnabled() {
		return 0, false
	}
	v := r.Header.Get("X-Demo-User")
	if v == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(v, 10, 64)
	return id, err == nil && id != 0
}

func registerDemoRoutes(a *API, mux *http.ServeMux) {
	if !demoEnabled() {
		return
	}
	// Simulated Telegram updates for local demo/tests (no real token):
	// customer message, owner reply-by-copy, edit/delete/reaction.
	mux.HandleFunc("POST /api/sim/customer", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			User      User   `json:"user"`
			Text      string `json:"text"`
			MediaKind string `json:"media_kind"`
			MediaID   string `json:"media_id"`
		}
		if !decode(r, &body) || body.User.ID == 0 {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		a.Store.UpsertUser(body.User)
		a.Store.RecordRequest()
		m, err := a.Store.CustomerMessage(body.User.ID, body.Text, body.MediaKind, body.MediaID, 0)
		a.Store.RecordError(err)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, m)
	})
	mux.HandleFunc("POST /api/sim/owner-reply", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			CopyID int64  `json:"copy_id"`
			Text   string `json:"text"`
		}
		if !decode(r, &body) {
			writeJSON(w, 400, map[string]string{"error": "bad json"})
			return
		}
		m, err := a.Store.OwnerReplyByCopy(body.CopyID, body.Text, "", "")
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, 200, m)
	})
}
