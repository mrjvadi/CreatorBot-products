package web

import (
	panelv1 "github.com/mrjvadi/platform-contracts/panel/v1"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/panelapi/panelapitest"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// getsOfTheDefaultPanel are the GETs the panel makes that need nothing but the
// core store; the feature registrars (folders, payments, ...) are covered by
// their own tests with their own stores.
func getsOfTheDefaultPanel() []string {
	return []string{"/api/me", "/api/codes", "/api/codes/abc", "/api/settings", "/api/admins", "/api/stats", "/api/users",
		"/api/users/300", "/api/status", "/api/broadcasts"}
}

// The panel reads every list with .length and .map: a null there blanks the
// page. Each GET is walked on a store that is empty and on one with a code
// without items, a user, a broadcast and another admin.
func TestNoPanelEndpointSendsNullWhereTheTypeIsAList(t *testing.T) {
	h := newHarness(t)
	sign := func(r *http.Request) { r.Header.Set(panelv1.HeaderIdentity, h.token(h.owner)) }
	walk := func(stage string) {
		for _, p := range getsOfTheDefaultPanel() {
			w := httptest.NewRecorder()
			r := httptest.NewRequest(http.MethodGet, p, nil)
			sign(r)
			h.h.ServeHTTP(w, r)
			if w.Code == http.StatusNotFound && p == "/api/users/300" {
				continue // not made yet in the empty stage
			}
			if w.Code/100 != 2 {
				t.Fatalf("%s GET %s: %d %s", stage, p, w.Code, w.Body)
			}
			panelapitest.NoNulls(t, stage+" GET "+p, w.Body.Bytes(), uploaderNullable[p]...)
		}
	}
	walk("one code with items")
	h.st.codes = map[code.Slug]code.Code{}
	bare, _ := code.New("id-bare", "abc", "Bare", h.owner, h.now)
	h.st.codes["abc"] = bare
	h.st.users = []store.User{{TelegramID: 300, FirstSeenAt: h.now, LastSeenAt: h.now}}
	h.st.broadcasts = []store.Broadcast{{ID: 1, Kind: "text", Text: "hi", Status: store.BroadcastQueued, CreatedAt: h.now.Add(-time.Hour)}}
	walk("a code without items, a user, a broadcast")
	h.st.codes, h.st.users, h.st.broadcasts = map[code.Slug]code.Code{}, nil, nil
	for _, p := range []string{"/api/codes", "/api/users", "/api/broadcasts", "/api/admins"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, p, nil)
		sign(r)
		h.h.ServeHTTP(w, r)
		panelapitest.NoNulls(t, "empty GET "+p, w.Body.Bytes(), uploaderNullable[p]...)
	}
}

// uploaderNullable lists the fields the TypeScript types declare as nullable.
var uploaderNullable = map[string][]string{
	"/api/codes":      {"[].expires_at"},
	"/api/codes/abc":  {"expires_at"},
	"/api/users":      {"items[].banned_at"},
	"/api/users/300":  {"banned_at"},
	"/api/broadcasts": {"[].started_at", "[].finished_at", "[].limited_until", "[].delete_requested_at"},
}
