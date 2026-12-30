// Package paneltest is the shared test kit of the panel drivers: a gate to put
// in front of an imitation panel server, and the contract every driver must
// pass, so six drivers are held to one list of behaviours and not six.
package paneltest

import (
	"bytes"
	"net/http"
	"sync"
	"sync/atomic"
)

// Gate wraps an imitation panel and breaks it on demand.
type Gate struct {
	inner   http.Handler
	isLogin func(*http.Request) bool
	logins  atomic.Int32

	mu       sync.Mutex
	failNext int
	failAll  int
}

// NewGate wraps inner; isLogin says which requests are logins (counted, and
// not hit by FailNext). A nil isLogin means the panel has no login.
func NewGate(inner http.Handler, isLogin func(*http.Request) bool) *Gate {
	return &Gate{inner: inner, isLogin: isLogin}
}

// FailNext answers the next request that is not a login with status.
func (g *Gate) FailNext(status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failNext = status
}

// FailAll answers every request with status until FailAll(0).
func (g *Gate) FailAll(status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failAll = status
}

// Logins counts the login requests the panel has seen.
func (g *Gate) Logins() int { return int(g.logins.Load()) }

func (g *Gate) take(login bool) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failAll != 0 {
		return g.failAll
	}
	if !login && g.failNext != 0 {
		s := g.failNext
		g.failNext = 0
		return s
	}
	return 0
}

// ServeHTTP implements http.Handler.
func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	login := g.isLogin != nil && g.isLogin(r)
	if login {
		g.logins.Add(1)
	}
	if s := g.take(login); s != 0 {
		http.Error(w, "gate", s)
		return
	}
	g.inner.ServeHTTP(w, r)
}

// SyncBuffer is a bytes.Buffer safe to use as a log sink from many goroutines.
type SyncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

// Write implements io.Writer.
func (s *SyncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

// String returns everything written.
func (s *SyncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
