package xui_test

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/panel/xui"
)

func TestXUIPowerTools(t *testing.T) {
	srv := paneltest.NewXUI("a", "b")
	gate := paneltest.NewGate(srv.Handler(), srv.IsLogin)
	ts := httptest.NewServer(gate)
	defer ts.Close()
	p, _ := xui.New(panel.Config{Kind: panel.KindXUI, BaseURL: ts.URL, Username: "a", Password: "b", Inbounds: []string{"1"}})
	if got, want := panel.CapsOf(p), (panel.Caps{Online: true, LastSeen: true, ConnectedIPs: true, ClearIPs: true, DeviceLimit: true, OnHold: true}); got != want {
		t.Fatalf("caps %+v", got)
	}
	u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "held_01", OnHoldDays: 7})
	if err != nil || u.Status != panel.StatusOnHold {
		t.Fatalf("%+v %v", u, err)
	}
	if got := srv.Client("held_01")["expiryTime"]; got != float64(-7*86_400_000) {
		t.Fatalf("expiryTime %v: 3x-ui wants the negative duration in ms", got)
	}
	seen := time.Date(2026, 12, 20, 11, 59, 0, 0, time.UTC)
	srv.SetLastOnline("held_01", seen.UnixMilli())
	got, err := p.GetUser(t.Context(), "held_01")
	if err != nil || !got.OnlineAt.Equal(seen) {
		t.Fatalf("lastOnline %v %v", got.OnlineAt, err)
	}
	// connected IPs: the panel's words for «none», then a list, then cleared
	if ips, err := p.ConnectedIPs(t.Context(), "held_01"); err != nil || ips == nil || len(ips) != 0 {
		t.Fatalf("no record = %v, %v; want an empty non-nil list", ips, err)
	}
	srv.SetIPs("held_01", "1.2.3.4", "5.6.7.8")
	if ips, err := p.ConnectedIPs(t.Context(), "held_01"); err != nil || len(ips) != 2 || ips[1] != "5.6.7.8" {
		t.Fatalf("%v %v", ips, err)
	}
	if err := p.ClearIPs(t.Context(), "held_01"); err != nil || len(srv.IPsOf("held_01")) != 0 {
		t.Fatalf("%v %v", err, srv.IPsOf("held_01"))
	}
	// device limit goes into the client's limitIp and keeps the rest of the client
	if err := p.SetDeviceLimit(t.Context(), "held_01", 3); err != nil {
		t.Fatal(err)
	}
	c := srv.Client("held_01")
	if c["limitIp"] != float64(3) || c["expiryTime"] != float64(-7*86_400_000) {
		t.Fatalf("%v", c)
	}
	if u, _ := p.GetUser(t.Context(), "held_01"); u.DeviceLimit != 3 {
		t.Fatalf("device limit %d", u.DeviceLimit)
	}
	if err := p.SetDeviceLimit(t.Context(), "held_01", -1); err == nil {
		t.Fatal("a negative limit must be refused")
	}
	if _, err := p.ConnectedIPs(t.Context(), "nobody_1"); err == nil {
		t.Fatal("a missing client has no IPs")
	}
}
