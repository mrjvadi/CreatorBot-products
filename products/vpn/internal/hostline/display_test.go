package hostline

import (
	"strings"
	"testing"
	"time"
)

// LAW-BOT-VPN-09: a display host stands beside the real line in the configs,
// at 127.0.0.1:1 with a made-up id, and its name follows the account.
func TestADisplayHostStandsBesideTheRealLineAndFollowsTheAccount(t *testing.T) {
	real := "vless://real-uuid@de.example.com:443?type=tcp&security=tls#real"
	in := []Inbound{{Protocol: "vless", Network: "tcp", Port: 443, Hosts: []Host{
		{ID: 7, Display: true, Enabled: true, Remark: "نمایشی | {DATA_LEFT} | {DAYS_LEFT} روز",
			Address: []string{"evil.example.com"}, Port: 8443, Security: "tls"},
	}}}
	end := time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC)
	account := Account{Username: "ali", Status: "active", Used: 2 << 30, Total: 10 << 30,
		Expires: &end, Now: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	got := Rewrite([]string{real}, in, account, func(int) int { return 0 })
	if len(got) != 2 || got[0] != real {
		t.Fatalf("configs: %v", got)
	}
	demo := got[1]
	if !IsInfo(demo) || !strings.Contains(demo, "@127.0.0.1:1?") || strings.Contains(demo, "real-uuid") ||
		strings.Contains(demo, "evil.example.com") || !strings.Contains(demo, "8%20GB") {
		t.Fatalf("display line: %s", demo)
	}
	// A refresh after more use and time shows the new values.
	account.Used, account.Now = 5<<30, account.Now.AddDate(0, 0, 10)
	again := Rewrite([]string{real}, in, account, func(int) int { return 0 })
	if len(again) != 2 || again[1] == demo || !strings.Contains(again[1], "5%20GB") {
		t.Fatalf("refreshed display line: %v", again)
	}
	// Alone it is never served, and a tampered host is forced local.
	if alone := Rewrite(nil, in, account, func(int) int { return 0 }); len(alone) != 0 {
		t.Fatalf("display alone: %v", alone)
	}
	if n := in[0].Hosts[0].Normalized(); n.Address[0] != InfoHost || n.Port != InfoPort || n.Security != "" {
		t.Fatalf("normalized: %+v", n)
	}
}

// A display host whose inbound line cannot be tied still stands beside the
// other real lines, and several display hosts each get their own line.
func TestDisplayHostsWithoutATiedLineAndSeveralOfThem(t *testing.T) {
	real := "trojan://p@tr.example.com:443#real"
	in := []Inbound{{Protocol: "vless", Network: "tcp", Port: 443, Hosts: []Host{
		{ID: 1, Display: true, Enabled: true, Remark: "demo one"},
		{ID: 2, Display: true, Enabled: true, Remark: "demo two"},
		{ID: 3, Display: true, Enabled: false, Remark: "demo off"},
	}}}
	got := Rewrite([]string{real}, in, Account{Status: "active"}, func(int) int { return 0 })
	if len(got) != 3 || got[0] != real || !IsInfo(got[1]) || !IsInfo(got[2]) || got[1] == got[2] {
		t.Fatalf("configs: %v", got)
	}
}

// The name says display plainly, with English digits, and a display remark
// may not speak about a server it does not have.
func TestADisplayNameIsPlainAndChecked(t *testing.T) {
	link := DisplayLink(Host{ID: 9, Display: true, Remark: "حجم ۵ گیگ"}, Account{})
	if !strings.Contains(link, "%D9%86%D9%85%D8%A7%DB%8C%D8%B4%DB%8C") || strings.Contains(link, "%DB%B5") {
		t.Fatalf("display name: %s", link)
	}
	if field := Check(Host{Display: true, Remark: "x {SERVER_IP}"}); field != "remark" {
		t.Fatalf("server variable in a display remark: %q", field)
	}
}

// Without a real config line — only a web address or a comment — a display
// host is not served, and its id never collides with a sub display line.
func TestADisplayHostNeedsARealConfig(t *testing.T) {
	in := []Inbound{{Protocol: "vless", Network: "tcp", Port: 443, Hosts: []Host{
		{ID: 1, Display: true, Enabled: true, Remark: "demo"},
	}}}
	for _, links := range [][]string{{"https://panel.example/sub"}, {"# comment://x"}, {InfoLink(1, "x", Account{})}} {
		if got := Rewrite(links, in, Account{Status: "active"}, func(int) int { return 0 }); len(got) != len(links) {
			t.Fatalf("no real config, links %v gave %v", links, got)
		}
	}
	if DisplayLink(in[0].Hosts[0], Account{}) == InfoLink(1, "demo", Account{}) {
		t.Fatal("display host id collides with a sub display line")
	}
}

// One inbound whose kind the panel did not say can bind lines of two
// transports; its display host still stands only once.
func TestADisplayHostIsNotRepeatedAcrossGroups(t *testing.T) {
	links := []string{
		"vless://u@a.example.com:443?type=tcp&security=tls#one",
		"vless://u@a.example.com:443?type=ws&security=tls#two",
	}
	in := []Inbound{{Hosts: []Host{{ID: 5, Display: true, Enabled: true, Remark: "demo"}}}}
	got := Rewrite(links, in, Account{Status: "active"}, func(int) int { return 0 })
	shown := 0
	for _, l := range got {
		if IsInfo(l) {
			shown++
		}
	}
	if shown != 1 || len(got) != 3 {
		t.Fatalf("configs: %v", got)
	}
}

// An upstream display line is no base: neither Plain nor a real host may
// build on it, so a display host cannot stand on it alone.
func TestAnUpstreamDisplayLineIsNoBase(t *testing.T) {
	links := []string{InfoLink(1, "upstream", Account{})}
	s := NewSource(links, []Inbound{{Protocol: "vless", Network: "tcp", Port: 1}})
	if got := s.Plain(0); len(got) != 0 {
		t.Fatalf("plain from a display line: %v", got)
	}
	if got := s.Hosted(0, Host{Enabled: true, Remark: "fast", Address: []string{"b.example"}},
		Account{Status: "active"}, func(int) int { return 0 }); len(got) != 0 {
		t.Fatalf("real host on a display line: %v", got)
	}
}

// A real line hosts cannot rewrite still carries the display host beside it.
func TestADisplayHostBesideAWireGuardLine(t *testing.T) {
	in := []Inbound{{Protocol: "vless", Network: "tcp", Port: 443, Hosts: []Host{
		{ID: 4, Display: true, Enabled: true, Remark: "demo"},
	}}}
	got := Rewrite([]string{"wireguard://key@wg.example.com:51820#wg"}, in,
		Account{Status: "active"}, func(int) int { return 0 })
	if len(got) != 2 || !IsInfo(got[1]) {
		t.Fatalf("configs: %v", got)
	}
}

// In a composed sub list, a real WireGuard, SOCKS or SSR line is kept by
// Plain and by a real host, so a display host can stand beside it instead of
// the line vanishing and the display host never coming (LAW-BOT-VPN-09).
func TestOpaqueRealLinesStandInAComposedList(t *testing.T) {
	for _, tc := range []struct{ protocol, line string }{
		{"wireguard", "wireguard://key@wg.example.com:51820#wg"},
		{"socks", "socks://user:pass@so.example.com:1080#so"},
		{"socks", "socks5://user:pass@so.example.com:1080#so5"},
		{"wireguard", "wg://key@wg.example.com:51820#wg2"},
		{"ssr", "ssr://c3Ny.example.com:8388#ssr"},
	} {
		s := NewSource([]string{tc.line}, []Inbound{{Protocol: tc.protocol, Port: 51820}})
		if got := s.Plain(0); len(got) != 1 || got[0] != tc.line {
			t.Fatalf("%s plain: %v", tc.protocol, got)
		}
		got := s.Hosted(0, Host{Enabled: true, Remark: "fast", Address: []string{"b.example"}},
			Account{Status: "active"}, func(int) int { return 0 })
		// The connection stays; the chosen host's name stands on it
		// (LAW-BOT-VPN-11). An SSR body that does not decode takes the
		// neutral name, never the panel's.
		want := "#fast"
		if tc.protocol == "ssr" {
			want = "#VPN"
		}
		if len(got) != 1 || !strings.HasSuffix(got[0], want) ||
			strings.TrimSuffix(got[0], want) != strings.TrimSuffix(tc.line, "#"+strings.Split(tc.line, "#")[1]) {
			t.Fatalf("%s hosted: %v", tc.protocol, got)
		}
	}
	// Two WireGuard lines and a display host: both real lines stay.
	links := []string{"wireguard://k1@wg.example.com:51820#one", "wireguard://k2@wg.example.com:51820#two"}
	in := []Inbound{{Protocol: "wireguard", Port: 51820, Hosts: []Host{
		{ID: 6, Display: true, Enabled: true, Remark: "demo"},
		{ID: 7, Enabled: true, Remark: "fast", Address: []string{"b.example"}},
	}}}
	got := Rewrite(links, in, Account{Status: "active"}, func(int) int { return 0 })
	if len(got) != 3 || got[0] != "wireguard://k1@wg.example.com:51820#fast" ||
		got[1] != "wireguard://k2@wg.example.com:51820#fast" || !IsInfo(got[2]) {
		t.Fatalf("wireguard configs: %v", got)
	}
}
