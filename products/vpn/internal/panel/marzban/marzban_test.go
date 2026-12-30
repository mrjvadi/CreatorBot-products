package marzban_test

import (
	"log/slog"
	"net/http/httptest"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzban"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestMarzbanKeepsToTheContract(t *testing.T) {
	srv := paneltest.NewFamily(false, "admin", "hunter2-pass")
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	logs := &paneltest.SyncBuffer{}
	cfg := panel.Config{Kind: panel.KindMarzban, BaseURL: ts.URL, Username: "admin", Password: "hunter2-pass",
		Inbounds: []string{"vless", "trojan"}, Log: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	p, err := marzban.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bad := cfg
	bad.Password = "wrong-pass"
	badPanel, err := marzban.New(bad)
	if err != nil {
		t.Fatal(err)
	}
	paneltest.Contract(t, paneltest.Fixture{Panel: p, BadAuth: badPanel, Gate: gate,
		Secrets: []string{"hunter2-pass", "wrong-pass", "-secret"}, Logs: logs, ReloginOn401: true, Use: srv.Use})

	created := srv.Created()
	if len(created) == 0 {
		t.Fatal("no create reached the server")
	}
	proxies, _ := created[0]["proxies"].(map[string]any)
	if _, ok := proxies["vless"]; !ok || len(proxies) != 2 {
		t.Fatalf("proxies = %v, want vless and trojan", proxies)
	}
}

func TestMarzbanLinksAreAbsolute(t *testing.T) {
	srv := paneltest.NewFamily(false, "a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, _ := marzban.New(panel.Config{Kind: panel.KindMarzban, BaseURL: ts.URL, Username: "a", Password: "b", SubBaseURL: "https://sub.example"})
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02"})
	if err != nil {
		t.Fatal(err)
	}
	if u.SubURL != "https://sub.example/sub/bob_02" {
		t.Fatalf("SubURL = %q", u.SubURL)
	}
}

func TestMarzbanListsEveryAccountAcrossPages(t *testing.T) {
	srv := paneltest.NewFamily(false, "a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, _ := marzban.New(panel.Config{Kind: panel.KindMarzban, BaseURL: ts.URL, Username: "a", Password: "b"})
	p.PageSize = 2
	if all, err := p.ListUsers(t.Context()); err != nil || len(all) != 0 || all == nil {
		t.Fatalf("empty panel = %v, %v; want an empty non-nil list", all, err)
	}
	for _, n := range []string{"u_001", "u_002", "u_003", "u_004", "u_005"} {
		if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: n}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := p.ListUsers(t.Context())
	if err != nil || len(all) != 5 || all[4].Username != "u_005" {
		t.Fatalf("listed %d accounts (%v), want 5", len(all), err)
	}
}
