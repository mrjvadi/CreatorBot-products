package marzneshin_test

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzneshin"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestMarzneshinKeepsToTheContract(t *testing.T) {
	srv := paneltest.NewMarzneshin("admin", "hunter2-pass")
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	logs := &paneltest.SyncBuffer{}
	cfg := panel.Config{Kind: panel.KindMarzneshin, BaseURL: ts.URL, Username: "admin", Password: "hunter2-pass",
		Inbounds: []string{"2", "5"}, Log: slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	p, err := marzneshin.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	bad := cfg
	bad.Password = "wrong-pass"
	badPanel, err := marzneshin.New(bad)
	if err != nil {
		t.Fatal(err)
	}
	paneltest.Contract(t, paneltest.Fixture{Panel: p, BadAuth: badPanel, Gate: gate,
		Secrets: []string{"hunter2-pass", "wrong-pass", "-secret"}, Logs: logs, ReloginOn401: true, Use: srv.Use})

	body := srv.Created()[0]
	if ids, _ := body["service_ids"].([]any); len(ids) != 2 || ids[0] != float64(2) {
		t.Fatalf("service_ids = %v, want [2 5]", body["service_ids"])
	}
	if body["expire_strategy"] != "fixed_date" {
		t.Fatalf("expire_strategy = %v", body["expire_strategy"])
	}
}

func TestMarzneshinNeverExpiresWhenNoDateAndNeedsServices(t *testing.T) {
	srv := paneltest.NewMarzneshin("a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, err := marzneshin.New(panel.Config{Kind: panel.KindMarzneshin, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	if err != nil {
		t.Fatal(err)
	}
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02"})
	if err != nil || !u.ExpiresAt.IsZero() || srv.Created()[0]["expire_strategy"] != "never" {
		t.Fatalf("user %+v err %v body %v", u, err, srv.Created())
	}
	past := time.Now().Add(-time.Hour)
	if u, err = p.UpdateUser(t.Context(), "bob_02", panel.UpdateRequest{ExpiresAt: &past}); err != nil || u.Status != panel.StatusExpired {
		t.Fatalf("an account past its date must read expired: %+v %v", u, err)
	}
	if _, err := marzneshin.New(panel.Config{BaseURL: ts.URL, Inbounds: []string{"abc"}}); !errors.Is(err, panel.ErrRejected) {
		t.Errorf("a service id that is not a number was accepted: %v", err)
	}
	none, err := marzneshin.New(panel.Config{Kind: panel.KindMarzneshin, BaseURL: ts.URL, Username: "a", Password: "b"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := none.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_03"}); !errors.Is(err, panel.ErrRejected) || len(srv.Created()) != 1 {
		t.Errorf("an account without a service was made: %v", err)
	}
	if _, err := none.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_04", Inbounds: []string{"2", "3"}}); err != nil {
		t.Fatal(err)
	}
	if got := srv.Created()[1]["service_ids"]; fmt.Sprint(got) != "[2 3]" {
		t.Errorf("service_ids = %v", got)
	}
}

func TestMarzneshinListsEveryAccountAcrossPages(t *testing.T) {
	srv := paneltest.NewMarzneshin("a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, _ := marzneshin.New(panel.Config{Kind: panel.KindMarzneshin, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	p.PageSize = 2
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
