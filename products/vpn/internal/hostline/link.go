package hostline

import (
	"encoding/base64"
	"encoding/json"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// link is one parsed share link.
type link interface {
	scheme() string
	address() string
	port() int
	name() string
	transport() string
	security() string
	path() string
	with(h Host, account Account, pick Rand) string
}

func parse(raw string) (link, bool) {
	scheme, _, found := strings.Cut(raw, "://")
	if !found {
		return nil, false
	}
	switch strings.ToLower(scheme) {
	case "vless", "trojan", "hysteria2", "hy2", "hysteria", "tuic":
		return parseURI(raw)
	case "vmess":
		return parseVMess(raw)
	case "ss":
		return parseSS(raw)
	case "wireguard", "wg", "socks", "socks5", "ssr":
		return parseOpaque(raw)
	}
	return nil, false
}

// uri is vless, trojan and hysteria2: userinfo@host:port?query#name.
type uri struct{ u url.URL }

func parseURI(raw string) (link, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Port() == "" {
		return nil, false
	}
	return uri{u: *u}, true
}

func (l uri) scheme() string  { return l.u.Scheme }
func (l uri) address() string { return l.u.Hostname() }
func (l uri) name() string    { return l.u.Fragment }
func (l uri) port() int       { n, _ := strconv.Atoi(l.u.Port()); return n }

func (l uri) transport() string {
	if t := l.u.Query().Get("type"); t != "" {
		return t
	}
	return "tcp"
}

func (l uri) security() string { return l.u.Query().Get("security") }

func (l uri) path() string {
	q := l.u.Query()
	if p := q.Get("serviceName"); p != "" {
		return p
	}
	return q.Get("path")
}

func set(q url.Values, key, value string) {
	if value != "" {
		q.Set(key, value)
	}
}

func (l uri) with(h Host, account Account, pick Rand) string {
	c := changeOf(h, l, account, pick)
	u := l.u
	u.Host = hostPort(c, l)
	q := u.Query()
	set(q, "sni", c.sni)
	set(q, "host", c.host)
	if l.transport() == "grpc" {
		set(q, "serviceName", c.path)
	} else {
		set(q, "path", c.path)
	}
	set(q, "security", c.security)
	set(q, "alpn", c.alpn)
	set(q, "fp", c.fingerprint)
	if c.insecure {
		if family(u.Scheme) == "hysteria2" {
			q.Set("insecure", "1")
		} else {
			q.Set("allowInsecure", "1")
		}
	}
	if c.security == "none" {
		for _, k := range []string{"sni", "alpn", "fp", "pbk", "sid", "spx", "allowInsecure", "flow"} {
			q.Del(k)
		}
	}
	u.RawQuery = q.Encode()
	if c.remark != "" {
		u.Fragment, u.RawFragment = c.remark, ""
	}
	return u.String()
}

func hostPort(c change, l link) string {
	address, port := l.address(), l.port()
	if c.address != "" {
		address = c.address
	}
	if c.port != 0 {
		port = c.port
	}
	return net.JoinHostPort(address, strconv.Itoa(port))
}

// vmess is base64 of a JSON object.
type vmess struct{ m map[string]any }

func decode64(s string) ([]byte, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, true
		}
	}
	return nil, false
}

func parseVMess(raw string) (link, bool) {
	text, _, _ := strings.Cut(raw[len("vmess://"):], "#")
	body, ok := decode64(text)
	var m map[string]any
	if !ok || json.Unmarshal(body, &m) != nil || m == nil {
		return nil, false
	}
	return vmess{m: m}, true
}

func (l vmess) text(k string) string {
	switch v := l.m[k].(type) {
	case string:
		return v
	case float64:
		return strconv.Itoa(int(v))
	}
	return ""
}

func (l vmess) scheme() string    { return "vmess" }
func (l vmess) address() string   { return l.text("add") }
func (l vmess) name() string      { return l.text("ps") }
func (l vmess) port() int         { n, _ := strconv.Atoi(l.text("port")); return n }
func (l vmess) transport() string { return l.text("net") }

func (l vmess) security() string { return l.text("tls") }
func (l vmess) path() string     { return l.text("path") }

func (l vmess) with(h Host, account Account, pick Rand) string {
	c := changeOf(h, l, account, pick)
	m := map[string]any{}
	for k, v := range l.m {
		m[k] = v
	}
	put := func(k, v string) {
		if v != "" {
			m[k] = v
		}
	}
	put("add", c.address)
	if c.port != 0 {
		m["port"] = strconv.Itoa(c.port)
	}
	put("sni", c.sni)
	put("host", c.host)
	put("path", c.path)
	put("alpn", c.alpn)
	put("fp", c.fingerprint)
	put("ps", c.remark)
	switch c.security {
	case "tls":
		m["tls"] = "tls"
	case "none":
		m["tls"] = ""
		delete(m, "sni")
		delete(m, "alpn")
		delete(m, "fp")
	}
	if c.insecure {
		m["allowInsecure"] = true
	}
	out, err := json.Marshal(m)
	if err != nil {
		return ""
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(out)
}

// shadowsocks keeps the method and password and changes where it connects.
type shadowsocks struct {
	user   string // userinfo as written
	server string
	number int
	query  string
	title  string
	packed bool // the whole of user@host:port was one base64 text
}

func parseSS(raw string) (link, bool) {
	body, frag, _ := strings.Cut(raw[len("ss://"):], "#")
	title, err := url.PathUnescape(frag)
	if err != nil {
		title = frag
	}
	body, query, _ := strings.Cut(body, "?")
	out := shadowsocks{query: query, title: title}
	if !strings.Contains(body, "@") {
		dec, ok := decode64(body)
		if !ok {
			return nil, false
		}
		body, out.packed = string(dec), true
	}
	at := strings.LastIndex(body, "@")
	if at < 0 {
		return nil, false
	}
	out.user = body[:at]
	host, port, err := net.SplitHostPort(strings.TrimSuffix(body[at+1:], "/"))
	if err != nil {
		return nil, false
	}
	out.server = host
	out.number, err = strconv.Atoi(port)
	return out, err == nil
}

func (l shadowsocks) scheme() string    { return "ss" }
func (l shadowsocks) address() string   { return l.server }
func (l shadowsocks) name() string      { return l.title }
func (l shadowsocks) port() int         { return l.number }
func (l shadowsocks) transport() string { return "tcp" }

func (l shadowsocks) security() string { return "" }
func (l shadowsocks) path() string     { return "" }

func (l shadowsocks) with(h Host, account Account, pick Rand) string {
	c := changeOf(h, l, account, pick)
	out := "ss://" + l.user + "@" + hostPort(c, l)
	if l.packed {
		out = "ss://" + base64.StdEncoding.EncodeToString([]byte(l.user+"@"+hostPort(c, l)))
	}
	if l.query != "" {
		out += "?" + l.query
	}
	title := l.title
	if c.remark != "" {
		title = c.remark
	}
	if title != "" {
		out += "#" + url.PathEscape(title)
	}
	return out
}

// opaque is a real line of a kind hosts cannot rewrite (WireGuard, SOCKS,
// SSR): it is kept exactly as the panel gave it, so it can stand in a list
// beside a display host instead of vanishing from it (LAW-BOT-VPN-09).
type opaque struct {
	raw     string
	scheme_ string
	server  string
	number  int
	title   string
}

func parseOpaque(raw string) (link, bool) {
	scheme, _, found := strings.Cut(raw, "://")
	if !found || scheme == "" {
		return nil, false
	}
	out := opaque{raw: raw, scheme_: strings.ToLower(scheme)}
	if u, err := url.Parse(raw); err == nil {
		out.server, out.title = u.Hostname(), u.Fragment
		out.number, _ = strconv.Atoi(u.Port())
	}
	return out, true
}

func (l opaque) scheme() string                  { return l.scheme_ }
func (l opaque) address() string                 { return l.server }
func (l opaque) name() string                    { return l.title }
func (l opaque) port() int                       { return l.number }
func (l opaque) transport() string               { return "" }
func (l opaque) security() string                { return "" }
func (l opaque) path() string                    { return "" }
func (l opaque) with(Host, Account, Rand) string { return l.raw }
