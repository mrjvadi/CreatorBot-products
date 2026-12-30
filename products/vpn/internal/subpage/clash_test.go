package subpage

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestClashPerProtocol(t *testing.T) {
	vmess := "vmess://" + base64.StdEncoding.EncodeToString([]byte(`{"v":"2","ps":"vm ws","add":"v.example.com","port":"443","id":"11111111-1111-1111-1111-111111111111","aid":"0","scy":"auto","net":"ws","host":"cdn.example.com","path":"/ws","tls":"tls","sni":"v.example.com"}`))
	ssNew := "ss://" + base64.RawURLEncoding.EncodeToString([]byte("aes-256-gcm:pa55")) + "@s.example.com:8388#ss%20new"
	ssOld := "ss://" + base64.StdEncoding.EncodeToString([]byte("chacha20-ietf-poly1305:secret@o.example.com:8389")) + "#ss old"
	links := []string{
		"vless://22222222-2222-2222-2222-222222222222@a.example.com:443?type=ws&security=tls&sni=a.example.com&host=h.example.com&path=%2Fp&fp=chrome&alpn=h2,http/1.1#vless%20ws",
		"vless://33333333-3333-3333-3333-333333333333@r.example.com:443?type=tcp&security=reality&sni=www.example.org&fp=chrome&pbk=PUBKEY&sid=ab12&flow=xtls-rprx-vision#reality",
		"vless://44444444-4444-4444-4444-444444444444@g.example.com:443?type=grpc&security=tls&serviceName=svc#grpc",
		vmess,
		"trojan://pw@t.example.com:443?security=tls&sni=t.example.com&type=ws&path=/t&host=t.example.com#trojan",
		ssNew, ssOld,
		"hysteria2://x@h.example.com:443#nope",
		"vless://44444444-4444-4444-4444-444444444444@x.example.com:443?type=xhttp&security=tls#xhttp",
		"vless://44444444-4444-4444-4444-444444444444@dup.example.com:443#reality", // same name as another
	}
	res := ClashProfile(links)
	if res.Proxies != 8 || res.Skipped != 2 {
		t.Fatalf("proxies=%d skipped=%d\n%s", res.Proxies, res.Skipped, res.YAML)
	}
	for _, want := range []string{
		`type: "vless"`, `uuid: "22222222-2222-2222-2222-222222222222"`, `network: "ws"`, `ws-opts:`, `path: "/p"`, `Host: "h.example.com"`,
		`client-fingerprint: "chrome"`, `alpn: ["h2", "http/1.1"]`, `servername: "a.example.com"`,
		`reality-opts:`, `public-key: "PUBKEY"`, `short-id: "ab12"`, `flow: "xtls-rprx-vision"`,
		`grpc-service-name: "svc"`,
		`type: "vmess"`, `alterId: 0`, `cipher: "auto"`, `name: "vm ws"`, `Host: "cdn.example.com"`,
		`type: "trojan"`, `password: "pw"`, `sni: "t.example.com"`,
		`type: "ss"`, `cipher: "aes-256-gcm"`, `password: "pa55"`, `name: "ss new"`,
		`cipher: "chacha20-ietf-poly1305"`, `server: "o.example.com"`, `name: "ss old"`,
		`name: "reality 2"`, // duplicate names are made unique
		"rules:\n  - MATCH,Proxy",
	} {
		if !strings.Contains(res.YAML, want) {
			t.Errorf("missing %q in\n%s", want, res.YAML)
		}
	}
	if strings.Contains(res.YAML, "hysteria") || strings.Contains(res.YAML, "xhttp") {
		t.Errorf("skipped links leaked into the profile")
	}
}

func TestClashEmptyAndHostile(t *testing.T) {
	if r := ClashProfile(nil); r.Proxies != 0 || !strings.Contains(r.YAML, "MATCH,DIRECT") {
		t.Errorf("empty: %+v", r)
	}
	r := ClashProfile([]string{`vless://u@h.example.com:443#a"b` + "\n" + `injected: true`, "vless://@h:1", "vless://u@h:99999", "vmess://!!!", "ss://", "trojan://p@h:0"})
	if r.Proxies > 1 {
		t.Errorf("hostile: %+v", r)
	}
	if strings.Contains(r.YAML, "\ninjected: true") {
		t.Errorf("a name broke out of its scalar:\n%s", r.YAML)
	}
}

func TestParseLinks(t *testing.T) {
	plain := "vless://a@h:1#x\r\ntrojan://b@h:2#y\n\n"
	for _, body := range []string{plain, base64.StdEncoding.EncodeToString([]byte(plain)), base64.RawStdEncoding.EncodeToString([]byte(plain))} {
		if got := ParseLinks([]byte(body)); len(got) != 2 {
			t.Errorf("%q → %v", body[:10], got)
		}
	}
	if !IsClashYAML([]byte("port: 1\nproxies:\n - a")) || IsClashYAML([]byte("vless://x")) {
		t.Errorf("IsClashYAML")
	}
}

// Names must be unique and never shadow a group, and no control character
// may reach the YAML.
func TestClashNamesStayUnique(t *testing.T) {
	res := ClashProfile([]string{
		"trojan://p@a.example.com:443#x 2", "trojan://p@b.example.com:443#x", "trojan://p@c.example.com:443#x",
		"trojan://p@d.example.com:443#Auto", "trojan://p@e.example.com:443#bad%7Fname",
	})
	for _, want := range []string{`name: "x 2"`, `name: "x"`, `name: "x 3"`, `name: "Auto 2"`, `name: "badname"`} {
		if !strings.Contains(res.YAML, want) {
			t.Errorf("lacks %q in\n%s", want, res.YAML)
		}
	}
}

func TestClashTrojanRealityAndWhatCannotBeExpressed(t *testing.T) {
	res := ClashProfile([]string{"trojan://p@a.example.com:443?security=reality&pbk=KEY&sid=01&sni=s.example.com#r"})
	for _, want := range []string{`reality-opts:`, `public-key: "KEY"`, `short-id: "01"`, `sni: "s.example.com"`} {
		if !strings.Contains(res.YAML, want) {
			t.Errorf("trojan reality lacks %q in\n%s", want, res.YAML)
		}
	}
	vmessHTTP := base64.StdEncoding.EncodeToString([]byte(`{"add":"h.example.com","port":"80","id":"u","net":"tcp","type":"http"}`))
	res = ClashProfile([]string{
		"trojan://p@a.example.com:443?security=none#plain",
		"vless://u@a.example.com:443?type=tcp&headerType=http#obfs",
		"vless://u@a.example.com:443?encryption=mlkem768x25519plus.x#pq",
		"vmess://" + vmessHTTP,
	})
	if res.Proxies != 0 || res.Skipped != 4 {
		t.Errorf("proxies=%d skipped=%d\n%s", res.Proxies, res.Skipped, res.YAML)
	}
}
