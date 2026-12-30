package paneltest

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// bearer is the login and token check the Marzban-style panels share.
type bearer struct {
	user, pass string
	bmu        sync.Mutex
	tokens     map[string]bool
}

func newBearer(user, pass string) bearer {
	return bearer{user: user, pass: pass, tokens: map[string]bool{}}
}

func (b *bearer) isLogin(r *http.Request, path string) bool { return r.URL.Path == path }

// login answers the form login with a fresh token each time.
func (b *bearer) login(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("username") != b.user || r.FormValue("password") != b.pass {
		http.Error(w, `{"detail":"Incorrect username or password"}`, http.StatusUnauthorized)
		return
	}
	b.bmu.Lock()
	tok := fmt.Sprintf("tok-%d-secret", len(b.tokens)+1)
	b.tokens[tok] = true
	b.bmu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"access_token": tok, "token_type": "bearer"})
}

// authed lets only a request with an issued token through.
func (b *bearer) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		b.bmu.Lock()
		ok := b.tokens[tok]
		b.bmu.Unlock()
		if !ok {
			http.Error(w, `{"detail":"Could not validate credentials"}`, http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}
