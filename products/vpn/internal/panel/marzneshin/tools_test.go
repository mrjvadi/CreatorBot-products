package marzneshin_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/marzneshin"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestMarzneshinPowerTools(t *testing.T) {
	srv := paneltest.NewMarzneshin("a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, _ := marzneshin.New(panel.Config{Kind: panel.KindMarzneshin, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	if got, want := panel.CapsOf(p), (panel.Caps{Online: true, LastSeen: true, OnHold: true, RevokeSub: true}); got != want {
		t.Fatalf("caps %+v", got)
	}
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "held_01", OnHoldDays: 3})
	if err != nil || u.Status != panel.StatusOnHold {
		t.Fatalf("%+v %v", u, err)
	}
	body := srv.Created()[0]
	if body["expire_strategy"] != "start_on_first_use" || body["usage_duration"] != float64(3*86400) {
		t.Fatalf("create body %v", body)
	}
	seen := time.Date(2026, 12, 20, 11, 59, 0, 0, time.UTC)
	srv.SetOnline("held_01", seen)
	got, err := p.GetUser(t.Context(), "held_01")
	if err != nil || !got.OnlineAt.Equal(seen) {
		t.Fatalf("%v %v", got.OnlineAt, err)
	}
	rev, err := p.RevokeSub(t.Context(), "held_01")
	if err != nil || rev.SubURL == got.SubURL {
		t.Fatalf("revoke %q -> %q %v", got.SubURL, rev.SubURL, err)
	}
}
