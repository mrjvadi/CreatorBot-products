package pasarguard_test

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/panel/pasarguard"
)

func TestPasarguardKeepsToTheContract(t *testing.T) {
	srv := paneltest.NewFamily(true, "admin", "hunter2-pass")
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	logs := &paneltest.SyncBuffer{}
	cfg := panel.Config{Kind: panel.KindPasarguard, BaseURL: ts.URL, Username: "admin", Password: "hunter2-pass",
		Inbounds: []string{"3", "7"}, Log: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	p, err := pasarguard.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bad := cfg
	bad.Password = "wrong-pass"
	badPanel, err := pasarguard.New(bad)
	if err != nil {
		t.Fatal(err)
	}
	paneltest.Contract(t, paneltest.Fixture{Panel: p, BadAuth: badPanel, Gate: gate,
		Secrets: []string{"hunter2-pass", "wrong-pass", "-secret"}, Logs: logs, ReloginOn401: true, Use: srv.Use})

	created := srv.Created()
	groups, _ := created[0]["group_ids"].([]any)
	if len(groups) != 2 || groups[0] != float64(3) || groups[1] != float64(7) {
		t.Fatalf("group_ids = %v, want [3 7]", groups)
	}
	if _, has := created[0]["proxies"]; has {
		t.Fatal("pasarguard takes proxy_settings and groups, not marzban's proxies")
	}
}

func TestPasarguardReadsAnIsoExpiryAndNeedsGroups(t *testing.T) {
	srv := paneltest.NewFamily(true, "a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, err := pasarguard.New(panel.Config{Kind: panel.KindPasarguard, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	if err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(48 * time.Hour).Truncate(time.Second)
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02", ExpiresAt: exp})
	if err != nil || !u.ExpiresAt.Equal(exp) {
		t.Fatalf("expiry %v err %v, want %v", u.ExpiresAt, err, exp)
	}
	for _, in := range [][]string{{"x"}, {"0"}} {
		if _, err := pasarguard.New(panel.Config{BaseURL: ts.URL, Inbounds: in}); !errors.Is(err, panel.ErrRejected) {
			t.Errorf("groups %v accepted: %v", in, err)
		}
	}
	none, err := pasarguard.New(panel.Config{Kind: panel.KindPasarguard, BaseURL: ts.URL, Username: "a", Password: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := none.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_03"}); !errors.Is(err, panel.ErrRejected) || len(srv.Created()) != 1 {
		t.Errorf("an account in no group was made: %v", err)
	}
	if _, err := none.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_04", Inbounds: []string{"2", "3"}}); err != nil {
		t.Fatal(err)
	}
	if got := srv.Created()[1]["group_ids"]; fmt.Sprint(got) != "[2 3]" {
		t.Errorf("group_ids = %v", got)
	}
}
