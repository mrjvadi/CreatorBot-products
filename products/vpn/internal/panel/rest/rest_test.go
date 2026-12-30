package rest_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/rest"
)

// tokenServer logs in at /login and accepts only the newest token on /ping.
type tokenServer struct {
	logins atomic.Int32
	valid  atomic.Value
}

func (s *tokenServer) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /login", func(w http.ResponseWriter, _ *http.Request) {
		n := s.logins.Add(1)
		tok := fmt.Sprintf("t%d", n)
		s.valid.Store(tok)
		_, _ = w.Write([]byte(`{"access_token":"` + tok + `"}`))
	})
	mux.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {
		if v, _ := s.valid.Load().(string); r.Header.Get("Authorization") != "Bearer "+v {
			http.Error(w, "stale", http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	return mux
}

func client(base string) *rest.Client {
	cfg := panel.Config{Username: "u", Password: "pw-secret", BaseURL: base, Timeout: 2 * time.Second}
	return rest.FromConfig("test", cfg, rest.NewBearer("test", "/login", cfg), false, nil)
}

func TestOneLoginServesManyCalls(t *testing.T) {
	s := &tokenServer{}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	c := client(ts.URL)
	for range 10 {
		if err := c.Do(t.Context(), http.MethodGet, "/ping", nil, nil); err != nil {
			t.Fatal(err)
		}
	}
	if s.logins.Load() != 1 {
		t.Fatalf("logins = %d, want 1: the token must be cached", s.logins.Load())
	}
}

func TestManyCallsHittingAStaleTokenLogInOnce(t *testing.T) {
	s := &tokenServer{}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	c := client(ts.URL)
	if err := c.Do(t.Context(), http.MethodGet, "/ping", nil, nil); err != nil {
		t.Fatal(err)
	}
	s.valid.Store("rotated-by-the-panel")
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = c.Do(t.Context(), http.MethodGet, "/ping", nil, nil)
		}()
	}
	wg.Wait()
	// One for the first call, one shared by every racing 401 (a second login
	// would invalidate the token the others just got).
	if got := s.logins.Load(); got != 2 {
		t.Fatalf("logins = %d, want 2", got)
	}
}

func TestAStillStaleTokenAfterANewLoginIsAnAuthError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			_, _ = w.Write([]byte(`{"access_token":"x"}`))
			return
		}
		http.Error(w, "no", http.StatusUnauthorized)
	}))
	defer ts.Close()
	err := client(ts.URL).Do(t.Context(), http.MethodGet, "/ping", nil, nil)
	if !errors.Is(err, panel.ErrAuth) {
		t.Fatalf("err = %v, want ErrAuth", err)
	}
}

func TestStatusesSortIntoErrorClasses(t *testing.T) {
	cases := map[int]error{401: panel.ErrAuth, 403: panel.ErrAuth, 404: panel.ErrNotFound, 409: panel.ErrExists,
		400: panel.ErrRejected, 422: panel.ErrRejected, 408: panel.ErrUnavailable, 429: panel.ErrUnavailable,
		500: panel.ErrUnavailable, 503: panel.ErrUnavailable}
	for status, want := range cases {
		if err := rest.StatusError("k", "GET", "/p", status); !errors.Is(err, want) {
			t.Errorf("HTTP %d = %v, want %v", status, err, want)
		}
	}
	if rest.StatusError("k", "GET", "/p", 204) != nil {
		t.Error("2xx must be no error")
	}
}

func TestADeadPanelIsUnavailableAndTheErrorHoldsNeitherURLNorSecret(t *testing.T) {
	ts := httptest.NewServer(http.NotFoundHandler())
	url := ts.URL + "/ADMINPATH-secret"
	ts.Close()
	cfg := panel.Config{BaseURL: url, Token: "key-secret", Timeout: time.Second}
	c := rest.FromConfig("test", cfg, rest.Header{Name: "K", Value: "key-secret"}, false, nil)
	err := c.Do(t.Context(), http.MethodGet, "/x", nil, nil)
	if !errors.Is(err, panel.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	for _, leak := range []string{"ADMINPATH", "key-secret", "http://"} {
		if strings.Contains(err.Error(), leak) {
			t.Errorf("error %q holds %q", err, leak)
		}
	}
}

func TestACancelledCallIsNotBlamedOnThePanel(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(300 * time.Millisecond) }))
	defer ts.Close()
	cfg := panel.Config{BaseURL: ts.URL}
	c := rest.FromConfig("test", cfg, rest.Header{Name: "K", Value: "v"}, false, nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := c.Do(ctx, http.MethodGet, "/x", nil, nil)
	if !errors.Is(err, context.Canceled) || errors.Is(err, panel.ErrUnavailable) {
		t.Fatalf("err = %v, want context.Canceled only", err)
	}
}

func TestASlowPanelHitsTheTimeout(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { time.Sleep(400 * time.Millisecond) }))
	defer ts.Close()
	cfg := panel.Config{BaseURL: ts.URL, Timeout: 50 * time.Millisecond}
	c := rest.FromConfig("test", cfg, rest.Header{Name: "K", Value: "v"}, false, nil)
	if err := c.Do(t.Context(), http.MethodGet, "/x", nil, nil); !errors.Is(err, panel.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestAnUnreadableReplyIsUnavailable(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>proxy error")) }))
	defer ts.Close()
	cfg := panel.Config{BaseURL: ts.URL}
	c := rest.FromConfig("test", cfg, rest.Header{Name: "K", Value: "v"}, false, nil)
	var out map[string]any
	if err := c.Do(t.Context(), http.MethodGet, "/x", nil, &out); !errors.Is(err, panel.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestScrubHidesEverySecret(t *testing.T) {
	got := rest.Scrub("dial https://h/abc123/x with pw-1 and pw-1 again", []string{"abc123", "pw-1", ""})
	if strings.Contains(got, "abc123") || strings.Contains(got, "pw-1") {
		t.Fatalf("scrub left a secret: %q", got)
	}
}
