package linkaddr_test

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/linkaddr"
)

var rules = linkaddr.New("cdn.example.net", "", "panel.example.com:8000", "")

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func TestOnlyThePanelsOwnAddressIsReplaced(t *testing.T) {
	for _, c := range []struct{ name, in, want string }{
		{"subscription url keeps port and path", "https://panel.example.com:8000/sub/abc", "https://cdn.example.net:8000/sub/abc"},
		{"vless tls keeps the tls name", "vless://id@panel.example.com:443?security=tls&type=tcp#a",
			"vless://id@cdn.example.net:443?security=tls&sni=panel.example.com&type=tcp#a"},
		{"vless ws keeps the host header", "vless://id@panel.example.com:80?type=ws#a",
			"vless://id@cdn.example.net:80?host=panel.example.com&type=ws#a"},
		{"a link that names its own sni is left so", "trojan://p@panel.example.com:443?sni=other.org#a", "trojan://p@cdn.example.net:443?sni=other.org#a"},
		{"shadowsocks sip002", "ss://YWVzOnB3@panel.example.com:8388#n", "ss://YWVzOnB3@cdn.example.net:8388#n"},
		{"shadowsocks legacy", "ss://" + b64("aes:pw@panel.example.com:8388") + "#n", "ss://" + b64("aes:pw@cdn.example.net:8388") + "#n"},
		{"another server is another server", "vless://id@node2.example.org:443?security=tls#a", "vless://id@node2.example.org:443?security=tls#a"},
		{"unknown text", "hello", "hello"},
	} {
		if got := rules.Link(c.in); got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, c.want)
		}
	}
}

func TestVmessAddressTLSNameAndHost(t *testing.T) {
	in := "vmess://" + b64(`{"add":"panel.example.com","port":"443","tls":"tls","net":"ws","id":"x"}`)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(rules.Link(in), "vmess://"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"add":"cdn.example.net"`, `"sni":"panel.example.com"`, `"host":"panel.example.com"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("lacks %s: %s", want, raw)
		}
	}
}

func TestABodyIsRewrittenInItsOwnShape(t *testing.T) {
	list := "vless://id@panel.example.com:443#a\nvless://id@other.org:443#b"
	want := "vless://id@cdn.example.net:443#a\nvless://id@other.org:443#b"
	if got := string(rules.Body([]byte(list))); got != want {
		t.Error("plain:", got)
	}
	if got := string(rules.Body([]byte(b64(list)))); got != b64(want) {
		t.Error("base64:", got)
	}
	yaml := "proxies:\n  - name: a\n    server: panel.example.com\n  - {name: b, server: other.org}\n"
	got := string(rules.Body([]byte(yaml)))
	if !strings.Contains(got, "server: cdn.example.net\n") || !strings.Contains(got, "server: other.org") {
		t.Error("clash:", got)
	}
}

func TestOffChangesNothingAndTheTypedFromWins(t *testing.T) {
	link := "vless://id@panel.example.com:443#a"
	if got := linkaddr.New("", "", "panel.example.com", "").Link(link); got != link {
		t.Error(got)
	}
	r := linkaddr.New("cdn.example.net", "10.0.0.5", "panel.example.com", "")
	if r.Link(link) != link || r.Link("vless://id@10.0.0.5:1?security=tls#a") != "vless://id@cdn.example.net:1?security=tls#a" {
		t.Error("from is not honoured")
	}
}

func TestTheTypedAddressIsABareHost(t *testing.T) {
	for _, bad := range []string{"https://a.com", "a.com/path", "a.com:443", "a b", "-a.com"} {
		if _, err := linkaddr.Host(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	for _, ok := range []string{"", "CDN.Example.net", "1.2.3.4", "2001:db8::1"} {
		if _, err := linkaddr.Host(ok); err != nil {
			t.Error("refused", ok)
		}
	}
}
