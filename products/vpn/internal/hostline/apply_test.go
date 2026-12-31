package hostline_test

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/mrjvadi/products/vpn/internal/hostline"
)

var (
	first = func(int) int { return 0 }
	now   = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	end   = now.Add(10*24*time.Hour + 2*time.Hour)
	acc   = hostline.Account{Username: "ali_1", Status: "active", Used: 1 << 30, Total: 4 << 30, Expires: &end, Now: now}
)

func host(edit func(h *hostline.Host)) hostline.Host {
	h := hostline.Host{Remark: "DE {USERNAME} {DATA_LEFT} {DAYS_LEFT}", Address: []string{"cdn.example.com"}, Port: 2053,
		SNI: []string{"sni.example.com"}, HostHeader: []string{"front.example.com"}, Path: "/a b?x=1&y#z", Enabled: true}
	if edit != nil {
		edit(&h)
	}
	return h
}

func TestEveryProtocolAndTransportTakesTheHostsValuesEncoded(t *testing.T) {
	cases := map[string]struct{ protocol, network, security string }{
		"vless reality": {"vless", "tcp", "reality"}, "vless ws": {"vless", "ws", "tls"}, "vless grpc": {"vless", "grpc", "tls"},
		"vless httpupgrade": {"vless", "httpupgrade", "none"}, "vless xhttp": {"vless", "xhttp", "tls"},
		"trojan": {"trojan", "tcp", "tls"}, "hysteria2": {"hysteria2", "", "tls"},
	}
	for name, c := range cases {
		line := hostline.Line(sample(c.protocol, c.network, c.security, "203.0.113.5", 443), host(nil), acc, first)
		u, err := url.Parse(line)
		if err != nil {
			t.Fatal(name, err)
		}
		q := u.Query()
		key := "path"
		if c.network == "grpc" {
			key = "serviceName"
		}
		if u.Host != "cdn.example.com:2053" || q.Get("sni") != "sni.example.com" || q.Get("host") != "front.example.com" ||
			q.Get(key) != "/a b?x=1&y#z" || u.Fragment != "DE ali_1 3 GB 10" || u.User.Username() == "" {
			t.Errorf("%s: %s", name, line)
		}
		if c.security == "reality" && q.Get("security") != "reality" {
			t.Errorf("%s: the inbound's security was lost: %s", name, line)
		}
	}
}

func vmessOf(t *testing.T, line string) map[string]any {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(line, "vmess://"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestVMessAndShadowsocksTakeTheHostsValues(t *testing.T) {
	line := hostline.Line(sample("vmess", "ws", "tls", "203.0.113.5", 443), host(nil), acc, first)
	m := vmessOf(t, line)
	if m["add"] != "cdn.example.com" || m["port"] != "2053" || m["sni"] != "sni.example.com" || m["path"] != "/a b?x=1&y#z" || m["tls"] != "tls" {
		t.Error("vmess", m)
	}
	ss := hostline.Line(sample("shadowsocks", "", "", "203.0.113.5", 8388), host(nil), acc, first)
	if !strings.Contains(ss, "@cdn.example.com:2053#DE%20ali_1") {
		t.Error("ss", ss)
	}
	packed := "ss://" + base64.StdEncoding.EncodeToString([]byte("aes-128-gcm:p@ss@203.0.113.5:8388")) + "#x"
	got := hostline.Line(packed, host(nil), acc, first)
	body, _, _ := strings.Cut(strings.TrimPrefix(got, "ss://"), "#")
	raw, _ := base64.StdEncoding.DecodeString(body)
	if string(raw) != "aes-128-gcm:p@ss@cdn.example.com:2053" {
		t.Error("packed ss", string(raw))
	}
}

func TestIPv6SeveralAddressesAndAWildcard(t *testing.T) {
	base := sample("vless", "tcp", "tls", "2001:db8::9", 443)
	u, _ := url.Parse(hostline.Line(base, hostline.Host{Remark: "{SERVER_IPV6}", Enabled: true}, acc, first))
	if u.Host != "[2001:db8::9]:443" || u.Fragment != "2001:db8::9" {
		t.Error(u.String())
	}
	h := host(func(h *hostline.Host) { h.Address = []string{"2001:db8::1", "[2001:db8::2]"}; h.Port = 0 })
	for i, want := range []string{"[2001:db8::1]:443", "[2001:db8::2]:443"} {
		got, _ := url.Parse(hostline.Line(base, h, acc, func(n int) int { return i % n }))
		if got.Host != want {
			t.Error(got.Host, want)
		}
	}
	h = host(func(h *hostline.Host) {
		h.Address, h.SNI, h.SNIAsHost = []string{"*.cdn.example.com"}, []string{"*.example.net"}, true
	})
	got, _ := url.Parse(hostline.Line(base, h, acc, first))
	if got.Hostname() != "aaaaaaaa.cdn.example.com" || got.Query().Get("host") != got.Query().Get("sni") || got.Query().Get("sni") != "aaaaaaaa.example.net" {
		t.Error(got.String())
	}
}

func TestAVariableIsReplacedOnceAndAHostileValueStaysAValue(t *testing.T) {
	evil := acc
	evil.Username = "{DATA_LIMIT}\n@evil.example:1?security=none#"
	h := host(func(h *hostline.Host) { h.Remark, h.Address = "{USERNAME} {NOPE} {", []string{"{USERNAME}"} })
	base := sample("vless", "ws", "tls", "203.0.113.5", 443)
	u, err := url.Parse(hostline.Line(base, h, evil, first))
	if err != nil || u.Host != "203.0.113.5:2053" || u.Query().Get("security") != "tls" {
		t.Fatal(u, err)
	}
	if u.Fragment != "{DATA_LIMIT}@evil.example:1?security=none# {NOPE} {" {
		t.Errorf("%q", u.Fragment)
	}
}

func TestOnlyHostsThatAreOnForTheAccountMakeLines(t *testing.T) {
	links := []string{sample("vless", "tcp", "tls", "203.0.113.5", 443), sample("trojan", "tcp", "tls", "203.0.113.5", 2083), "wireguard://x"}
	in := []hostline.Inbound{
		{Protocol: "vless", Port: 443, Hosts: []hostline.Host{
			host(nil), host(func(h *hostline.Host) { h.Status = []string{"expired"} }), host(func(h *hostline.Host) { h.Enabled = false }),
			host(func(h *hostline.Host) { h.Remark = "second" })}},
		{Protocol: "trojan", Port: 2083, Hosts: []hostline.Host{host(func(h *hostline.Host) { h.Enabled = false })}},
	}
	got := hostline.Rewrite(links, in, acc, first)
	if len(got) != 4 || !strings.HasSuffix(got[1], "#second") || got[2] != links[1] || got[3] != "wireguard://x#VPN" {
		t.Fatalf("%q", got)
	}
}

func TestAHostIsChecked(t *testing.T) {
	ok := hostline.Host{Remark: "{USERNAME}", Address: []string{"*.a.com", "{SERVER_IP}", "2001:db8::1"}, Port: 443, SNI: []string{"a.com"}}
	if f := hostline.Check(ok); f != "" {
		t.Fatal(f)
	}
	for field, edit := range map[string]func(h *hostline.Host){
		"remark":      func(h *hostline.Host) { h.Remark = "a\nb" },
		"address":     func(h *hostline.Host) { h.Address = []string{"a.com/x"} },
		"port":        func(h *hostline.Host) { h.Port = 70000 },
		"sni":         func(h *hostline.Host) { h.SNI = []string{"{USERNAME}"} },
		"host_header": func(h *hostline.Host) { h.HostHeader = []string{"a b"} },
		"path":        func(h *hostline.Host) { h.Path = "\r\n" },
		"security":    func(h *hostline.Host) { h.Security = "xtls" },
		"alpn":        func(h *hostline.Host) { h.ALPN = []string{"h9"} },
		"fingerprint": func(h *hostline.Host) { h.Fingerprint = "x" },
		"status":      func(h *hostline.Host) { h.Status = []string{"gone"} },
	} {
		h := ok
		edit(&h)
		if got := hostline.Check(h); got != field {
			t.Errorf("%s: %q", field, got)
		}
	}
}

func FuzzALineStaysOneCleanLineToTheChosenServer(f *testing.F) {
	f.Add("DE {USERNAME}", "a.example.com", "sni.example.com", "/p", "u")
	f.Add("\x00#?&", "a b", "@", "\n", "{USERNAME}@x")
	f.Fuzz(func(t *testing.T, remark, address, sni, path, user string) {
		a := acc
		a.Username = user
		h := hostline.Host{Remark: remark, Address: []string{address}, SNI: []string{sni}, Path: path, Enabled: true}
		for _, protocol := range []string{"vless", "trojan", "vmess", "shadowsocks", "hysteria2"} {
			line := hostline.Line(sample(protocol, "ws", "tls", "203.0.113.5", 443), h, a, first)
			if line == "" || strings.IndexFunc(line, func(r rune) bool { return unicode.IsControl(r) || r == ' ' }) >= 0 {
				t.Fatalf("%s: %q", protocol, line)
			}
			if protocol == "vmess" {
				continue
			}
			u, err := url.Parse(line)
			if err != nil || u.Port() != "443" {
				t.Fatalf("%s: %q %v", protocol, line, err)
			}
		}
	})
}

func vlessLine(network, security string, port int, address, name string) string {
	u, err := url.Parse(sample("vless", network, security, address, port))
	if err != nil {
		panic(err)
	}
	u.Fragment = name
	return u.String()
}

func named(name string) hostline.Host {
	return hostline.Host{Remark: name, Address: []string{"own.example.com"}, Enabled: true}
}

func names(t *testing.T, lines []string) string {
	t.Helper()
	var out []string
	for _, l := range lines {
		u, err := url.Parse(l)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, u.Fragment+"@"+u.Host)
	}
	return strings.Join(out, " ")
}

// A panel with hosts of its own gives several lines for one inbound.
func TestSeveralPanelLinesOfOneInboundGiveOneBase(t *testing.T) {
	links := []string{vlessLine("tcp", "tls", 8443, "a.panel", "p1"), vlessLine("tcp", "tls", 443, "b.panel", "p2"),
		vlessLine("tcp", "tls", 2096, "c.panel", "p3")}
	in := []hostline.Inbound{{Protocol: "vless", Network: "tcp", Security: "tls", Port: 443, Hosts: []hostline.Host{named("one"), named("two")}}}
	if got := names(t, hostline.Rewrite(links, in, acc, first)); got != "one@own.example.com:443 two@own.example.com:443" {
		t.Error(got)
	}
	in[0].Hosts = nil
	if got := hostline.Rewrite(links, in, acc, first); len(got) != 3 || got[0] != links[0] {
		t.Error("without a host the panel's lines are not kept", got)
	}
}

// A group holds several inbounds: each line is tied to its own, and one that
// cannot be told apart keeps its connection and takes a neutral name, never
// the panel's (LAW-BOT-VPN-11).
func TestAGroupOfSeveralInbounds(t *testing.T) {
	links := []string{
		vlessLine("tcp", "reality", 443, "a.panel", "reality-1"), vlessLine("tcp", "reality", 4443, "b.panel", "reality-2"),
		vlessLine("ws", "tls", 8080, "a.panel", "ws-1"), vlessLine("tcp", "tls", 9999, "c.panel", "unclear"),
		sample("trojan", "tcp", "tls", "a.panel", 2053),
	}
	in := []hostline.Inbound{
		{Protocol: "vless", Network: "raw", Security: "reality", Port: 443, Hosts: []hostline.Host{named("R")}},
		{Protocol: "vless", Network: "ws", Port: 8080, Hosts: []hostline.Host{named("W")}},
		{Protocol: "vless", Network: "tcp", Security: "none", Port: 8880, Hosts: []hostline.Host{named("P")}},
	}
	got := names(t, hostline.Rewrite(links, in, acc, first))
	want := "R@own.example.com:443 W@own.example.com:8080 VPN@c.panel:9999 VPN@a.panel:2053"
	if got != want {
		t.Error(got)
	}
}

func TestAnInboundNobodyDescribedKeepsEachKindOfLine(t *testing.T) {
	links := []string{vlessLine("ws", "tls", 443, "a.panel", "x"), vlessLine("grpc", "tls", 444, "a.panel", "y"),
		sample("trojan", "tcp", "tls", "a.panel", 2053)}
	alone := []hostline.Inbound{{Hosts: []hostline.Host{named("H")}}}
	if got := names(t, hostline.Rewrite(links, alone, acc, first)); got != "H@own.example.com:443 H@own.example.com:444 H@own.example.com:2053" {
		t.Error(got)
	}
	two := []hostline.Inbound{{Hosts: []hostline.Host{named("H")}}, {}}
	// Connection fields are never guessed; with the name not certain the
	// panel's name is dropped for a neutral one (LAW-BOT-VPN-11).
	if got := names(t, hostline.Rewrite(links, two, acc, first)); got != "VPN@a.panel:443 VPN@a.panel:444 VPN@a.panel:2053" {
		t.Error("lines of two unknown inbounds were guessed", got)
	}
}

func sample(protocol, network, security, address string, port int) string {
	return hostline.Sample(hostline.Inbound{Protocol: protocol, Network: network, Security: security, Port: port}, address)
}
