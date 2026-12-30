package hiddify_test

import (
	"errors"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/hiddify"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

const (
	proxyPath = "/ADMINPATH-secret"
	apiKey    = "key-0000-secret"
)

func newPanel(t *testing.T, base string, logs *paneltest.SyncBuffer, key string) *hiddify.Panel {
	t.Helper()
	cfg := panel.Config{Kind: panel.KindHiddify, BaseURL: base + proxyPath, Token: key, SubBaseURL: "https://sub.example/c"}
	if logs != nil {
		cfg.Log = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	p, err := hiddify.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestHiddifyKeepsToTheContract(t *testing.T) {
	srv := paneltest.NewHiddify(proxyPath, apiKey)
	gate := paneltest.NewGate(srv.Handler(), nil)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	logs := &paneltest.SyncBuffer{}
	paneltest.Contract(t, paneltest.Fixture{
		Panel: newPanel(t, ts.URL, logs, apiKey), BadAuth: newPanel(t, ts.URL, logs, "wrong-key"), Gate: gate,
		Secrets: []string{apiKey, "wrong-key", "ADMINPATH-secret"}, Logs: logs,
		ExpiryTolerance: 49 * time.Hour, // whole days, rounded up
		Use:             srv.Use,
	})
}

func TestHiddifyRoundsAnExpiryUpToTheNextDayNeverDown(t *testing.T) {
	srv := paneltest.NewHiddify(proxyPath, apiKey)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p := newPanel(t, ts.URL, nil, apiKey)
	want := time.Now().Add(10*24*time.Hour + time.Hour)
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02", ExpiresAt: want})
	if err != nil {
		t.Fatal(err)
	}
	if u.ExpiresAt.Before(want) {
		t.Fatalf("expiry %v is before the paid time %v", u.ExpiresAt, want)
	}
	if !strings.HasPrefix(u.SubURL, "https://sub.example/c/00000000-") {
		t.Fatalf("SubURL = %q", u.SubURL)
	}
}

func TestHiddifyNeedsAnAPIKey(t *testing.T) {
	_, err := hiddify.New(panel.Config{BaseURL: "https://x.example/p"})
	if !errors.Is(err, panel.ErrAuth) {
		t.Fatalf("err = %v, want ErrAuth", err)
	}
}
