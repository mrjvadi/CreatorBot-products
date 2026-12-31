package hostline_test

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/hostline"
)

func pick0(int) int { return 0 }

// A line that cannot be tied to one inbound takes the owner's name where
// every possible inbound agrees on it, and only the name changes.
func TestAnUnboundLineTakesTheOwnersName(t *testing.T) {
	line := "vless://11111111-1111-4111-8111-111111111111@panel.example.com:443?type=tcp&security=tls&sni=panel.example.com#panel-name"
	host := hostline.Host{Enabled: true, Remark: "سرویس تازه {USERNAME}", Address: []string{"cdn.example.com"}}
	in := []hostline.Inbound{
		{Protocol: "vless", Network: "tcp", Security: "tls", Port: 443, Hosts: []hostline.Host{host}},
		{Protocol: "vless", Network: "tcp", Security: "tls", Port: 443, Hosts: []hostline.Host{host}},
	}
	got, uncertain := hostline.RewriteChecked([]string{line}, in, hostline.Account{Username: "ali", Status: "active"}, pick0)
	if uncertain || len(got) != 1 {
		t.Fatalf("uncertain=%v got=%v", uncertain, got)
	}
	u, err := url.Parse(got[0])
	if err != nil || u.Fragment != "سرویس تازه ali" || u.Host != "panel.example.com:443" ||
		u.Query().Get("sni") != "panel.example.com" || strings.Contains(got[0], "panel-name") {
		t.Fatalf("renamed line: %s err=%v", got[0], err)
	}
}

// Where the name cannot be told, the panel's name is dropped for a neutral
// one and the caller is told to warn the owner; the line still serves.
func TestAnUncertainNameBecomesNeutral(t *testing.T) {
	line := "vless://11111111-1111-4111-8111-111111111111@panel.example.com:443?type=tcp&security=tls#panel-name"
	in := []hostline.Inbound{
		{Protocol: "vless", Network: "tcp", Security: "tls", Port: 443,
			Hosts: []hostline.Host{{Enabled: true, Remark: "one", Address: []string{"a.example.com"}}}},
		{Protocol: "vless", Network: "tcp", Security: "tls", Port: 443,
			Hosts: []hostline.Host{{Enabled: true, Remark: "two", Address: []string{"b.example.com"}}}},
	}
	got, uncertain := hostline.RewriteChecked([]string{line}, in, hostline.Account{Status: "active"}, pick0)
	if !uncertain || len(got) != 1 || !strings.HasSuffix(got[0], "#"+hostline.NeutralName) ||
		strings.Contains(got[0], "panel-name") {
		t.Fatalf("uncertain=%v got=%v", uncertain, got)
	}
}

// Opaque lines keep every connection field and take the chosen host's name
// in a composed sub, and the agreed name in Rewrite.
func TestOpaqueLinesTakeTheOwnersName(t *testing.T) {
	for _, line := range []string{
		"wireguard://key@wg.example.com:51820#panel-name",
		"wg://key@wg.example.com:51820#panel-name",
		"socks://user:pass@so.example.com:1080#panel-name",
		"socks5://user:pass@so.example.com:1080#panel-name",
	} {
		s := hostline.NewSource([]string{line}, []hostline.Inbound{{Protocol: "wireguard", Port: 51820}, {Protocol: "socks", Port: 1080}})
		at := 0
		if strings.HasPrefix(line, "socks") {
			at = 1
		}
		got := s.Hosted(at, hostline.Host{Enabled: true, Remark: "تازه #1", Address: []string{"b.example"}},
			hostline.Account{Status: "active"}, pick0)
		if len(got) != 1 || strings.Contains(got[0], "panel-name") ||
			!strings.HasSuffix(got[0], "#"+url.PathEscape("تازه #1")) ||
			strings.TrimSuffix(got[0], "#"+url.PathEscape("تازه #1")) != strings.TrimSuffix(line, "#panel-name") {
			t.Fatalf("%s hosted: %v", line, got)
		}
	}
	in := []hostline.Inbound{{Protocol: "wireguard", Port: 51820, Hosts: []hostline.Host{
		{Enabled: true, Remark: "fast", Address: []string{"b.example"}}}}}
	got := hostline.Rewrite([]string{"wireguard://key@wg.example.com:51820#panel-name"}, in,
		hostline.Account{Status: "active"}, pick0)
	if len(got) != 1 || got[0] != "wireguard://key@wg.example.com:51820#fast" {
		t.Fatalf("wireguard rewrite: %v", got)
	}
}

// SSR remarks change inside the validated body; nothing else moves.
func TestSSRRenameKeepsTheBody(t *testing.T) {
	pass := base64.RawURLEncoding.EncodeToString([]byte("secret"))
	old := base64.RawURLEncoding.EncodeToString([]byte("panel-name"))
	body := "ssr.example.com:8388:origin:aes-256-cfb:plain:" + pass + "/?remarks=" + old + "&group=Z3JvdXA"
	line := "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(body))
	s := hostline.NewSource([]string{line}, []hostline.Inbound{{Protocol: "ssr", Port: 8388}})
	got := s.Hosted(0, hostline.Host{Enabled: true, Remark: "تازه", Address: []string{"b.example"}},
		hostline.Account{Status: "active"}, pick0)
	if len(got) != 1 {
		t.Fatalf("ssr hosted: %v", got)
	}
	dec, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(got[0], "ssr://"))
	if err != nil || !strings.Contains(string(dec), "remarks="+base64.RawURLEncoding.EncodeToString([]byte("تازه"))) ||
		!strings.Contains(string(dec), "ssr.example.com:8388:origin:aes-256-cfb:plain:"+pass) ||
		strings.Contains(string(dec), old) {
		t.Fatalf("ssr body: %s err=%v", dec, err)
	}
}

// With no real host the panel's line is the documented behaviour, and a
// display host beside it does not rename it.
func TestNoRealHostKeepsThePanelLine(t *testing.T) {
	line := "vless://11111111-1111-4111-8111-111111111111@panel.example.com:443?type=tcp&security=tls#panel-name"
	in := []hostline.Inbound{{Protocol: "vless", Network: "tcp", Security: "tls", Port: 443,
		Hosts: []hostline.Host{{ID: 4, Display: true, Enabled: true, Remark: "demo"}}}}
	got, uncertain := hostline.RewriteChecked([]string{line}, in, hostline.Account{Status: "active"}, pick0)
	if uncertain || len(got) != 2 || got[0] != line || !hostline.IsInfo(got[1]) {
		t.Fatalf("uncertain=%v got=%v", uncertain, got)
	}
}

// A line from no possible inbound, and a line that cannot be read at all,
// still never carry the panel's name where a real host exists.
func TestNoPossibleInboundAndUnreadableLines(t *testing.T) {
	in := []hostline.Inbound{{Protocol: "vless", Network: "tcp", Port: 443,
		Hosts: []hostline.Host{{Enabled: true, Remark: "fast", Address: []string{"b.example"}}}}}
	links := []string{
		"trojan://pw@panel.example.com:8443?security=tls&type=tcp#panel-name",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"panel-name","add":"panel.example.com","port":"443","id":"11111111-1111-4111-8111-111111111111","net":"tcp"}`)) + "#panel-name",
		"ssr://!!!notbase64!!!#panel-name",
	}
	got, uncertain := hostline.RewriteChecked(links, in, hostline.Account{Status: "active"}, pick0)
	if !uncertain || len(got) != 3 {
		t.Fatalf("uncertain=%v got=%v", uncertain, got)
	}
	for _, l := range got {
		if strings.Contains(l, "panel-name") {
			t.Fatalf("panel name served: %s", l)
		}
	}
	if !strings.HasSuffix(got[0], "#"+hostline.NeutralName) || !strings.HasSuffix(got[2], "#"+hostline.NeutralName) {
		t.Fatalf("neutral names: %v", got)
	}
}

// The SSR group is a display name too: it never keeps the panel's name.
func TestSSRGroupDropped(t *testing.T) {
	pass := base64.RawURLEncoding.EncodeToString([]byte("secret"))
	body := "ssr.example.com:8388:origin:aes-256-cfb:plain:" + pass +
		"/?remarks=" + base64.RawURLEncoding.EncodeToString([]byte("panel-name")) +
		"&group=" + base64.RawURLEncoding.EncodeToString([]byte("panel-name"))
	line := "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(body))
	s := hostline.NewSource([]string{line}, []hostline.Inbound{{Protocol: "ssr", Port: 8388}})
	got := s.Hosted(0, hostline.Host{Enabled: true, Remark: "fast", Address: []string{"b.example"}},
		hostline.Account{Status: "active"}, pick0)
	dec, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(got[0], "ssr://"))
	if err != nil || strings.Contains(string(dec), "group=") ||
		strings.Contains(string(dec), base64.RawURLEncoding.EncodeToString([]byte("panel-name"))) {
		t.Fatalf("ssr body: %s err=%v", dec, err)
	}
}

// A remark of server variables alone expands to nothing on a line of the
// other family; the neutral name stands, never the panel's.
func TestAnEmptyExpandedRemarkBecomesNeutral(t *testing.T) {
	host := hostline.Host{Enabled: true, Remark: "{SERVER_IPV6}", Address: []string{"cdn.example.com"}}
	links := []string{
		"vless://11111111-1111-4111-8111-111111111111@203.0.113.5:443?type=tcp&security=tls#panel-name",
		"vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"panel-name","add":"203.0.113.5","port":"443","id":"11111111-1111-4111-8111-111111111111","net":"tcp"}`)),
		"ss://" + base64.StdEncoding.EncodeToString([]byte("aes-256-gcm:secret@203.0.113.5:8388")) + "#panel-name",
	}
	for _, line := range links {
		got := hostline.Line(line, host, hostline.Account{Status: "active"}, pick0)
		if got == "" || strings.Contains(got, "panel-name") {
			t.Fatalf("empty remark: %s -> %s", line, got)
		}
		if strings.HasPrefix(line, "vmess://") {
			dec, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(got, "vmess://"))
			if err != nil || !strings.Contains(string(dec), `"ps":"`+hostline.NeutralName+`"`) {
				t.Fatalf("vmess ps: %s err=%v", dec, err)
			}
		} else if !strings.HasSuffix(got, "#"+hostline.NeutralName) {
			t.Fatalf("neutral name: %s", got)
		}
	}
}
