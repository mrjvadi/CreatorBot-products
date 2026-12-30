package marzban_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzban"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestMarzbanPowerTools(t *testing.T) {
	srv := paneltest.NewFamily(false, "a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, _ := marzban.New(panel.Config{Kind: panel.KindMarzban, BaseURL: ts.URL, Username: "a", Password: "b"})
	want := panel.Caps{Online: true, LastSeen: true, OnHold: true, RevokeSub: true}
	if got := panel.CapsOf(p); got != want {
		t.Fatalf("caps %+v", got)
	}
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "held_01", DataLimit: 1 << 30, OnHoldDays: 7})
	if err != nil || u.Status != panel.StatusOnHold || !u.ExpiresAt.IsZero() {
		t.Fatalf("%+v %v", u, err)
	}
	body := srv.Created()[0]
	if body["status"] != "on_hold" || body["on_hold_expire_duration"] != float64(7*86400) || body["expire"] != float64(0) {
		t.Fatalf("create body %v", body)
	}
	seen := time.Date(2026, 12, 20, 11, 59, 0, 0, time.UTC)
	srv.SetOnline("held_01", seen)
	got, err := p.GetUser(t.Context(), "held_01")
	if err != nil || !got.OnlineAt.Equal(seen) {
		t.Fatalf("online_at %v %v", got.OnlineAt, err)
	}
	fresh, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "plain_01"})
	if err != nil || !fresh.OnlineAt.IsZero() {
		t.Fatalf("a never-connected account reports %v", fresh.OnlineAt)
	}
	old := got.SubURL
	rev, err := p.RevokeSub(t.Context(), "held_01")
	if err != nil || rev.SubURL == old {
		t.Fatalf("revoke: %q -> %q (%v)", old, rev.SubURL, err)
	}
	if _, err := p.RevokeSub(t.Context(), "nobody_1"); err == nil {
		t.Fatal("revoking a missing account must fail")
	}
}
