package pasarguard_test

import (
	"net/http/httptest"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/panel/pasarguard"
)

func TestPasarguardPowerTools(t *testing.T) {
	srv := paneltest.NewFamily(true, "a", "b")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	p, _ := pasarguard.New(panel.Config{Kind: panel.KindPasarguard, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	if got, want := panel.CapsOf(p), (panel.Caps{Online: true, LastSeen: true, OnHold: true, RevokeSub: true}); got != want {
		t.Fatalf("caps %+v", got)
	}
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "held_01", OnHoldDays: 5})
	if err != nil || u.Status != panel.StatusOnHold {
		t.Fatalf("%+v %v", u, err)
	}
	if body := srv.Created()[0]; body["status"] != "on_hold" || body["on_hold_expire_duration"] != float64(5*86400) {
		t.Fatalf("%v", body)
	}
	if rev, err := p.RevokeSub(t.Context(), "held_01"); err != nil || rev.SubURL == u.SubURL {
		t.Fatalf("%v %v", rev, err)
	}
}
