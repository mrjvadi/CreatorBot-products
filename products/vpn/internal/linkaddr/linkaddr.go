// Package linkaddr shows customers another server address (a CDN or a clean
// domain) instead of the panel's own. Only addresses that match are replaced,
// and a link that relied on the old name for TLS or for the Host header keeps
// that name, so it still reaches the same server. Pure: links are rewritten
// when they are shown and never stored.
package linkaddr

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// Rules says which addresses become which. The zero value changes nothing.
type Rules struct {
	from map[string]bool
	to   string
}

// New builds the rules: to replaces from, or, when from is empty, the hosts of
// the panel address and of its subscription address. An empty to is off.
func New(to, from, panelHost, subBaseURL string) Rules {
	r := Rules{to: strings.TrimSpace(to), from: map[string]bool{}}
	if r.to == "" {
		return Rules{}
	}
	if from = strings.TrimSpace(from); from != "" {
		r.add(from)
		return r
	}
	r.add(panelHost)
	if u, err := url.Parse(subBaseURL); err == nil {
		r.add(u.Host)
	}
	return r
}

func (r Rules) add(hostport string) {
	if h := bare(hostport); h != "" {
		r.from[h] = true
	}
}

// bare is the host without port and brackets, lower-cased.
func bare(hostport string) string {
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		hostport = h
	}
	return strings.ToLower(strings.Trim(hostport, "[]"))
}

var hostPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// ErrHost: not a host name or an IP address.
var ErrHost = errors.New("linkaddr: not a host name or IP address")

// Host validates what an owner types: a bare host name or IP address, with no
// scheme, port or path. "" stays "".
func Host(typed string) (string, error) {
	h := strings.ToLower(strings.TrimSpace(typed))
	if h == "" || net.ParseIP(h) != nil {
		return h, nil
	}
	if len(h) > 253 || !hostPattern.MatchString(h) {
		return "", ErrHost
	}
	return h, nil
}

// Off reports that nothing would be changed.
func (r Rules) Off() bool { return r.to == "" || len(r.from) == 0 }

func (r Rules) matches(host string) bool { return r.from[bare(host)] }

// Link rewrites one link: a subscription URL or a share link. Anything it does
// not understand is returned as it is.
func (r Rules) Link(link string) string {
	if r.Off() {
		return link
	}
	switch scheme, _, _ := strings.Cut(link, "://"); strings.ToLower(scheme) {
	case "http", "https":
		return r.web(link)
	case "vless", "trojan", "hysteria2", "hy2", "tuic":
		return r.share(link, strings.ToLower(scheme))
	case "vmess":
		return r.vmess(link)
	case "ss":
		return r.shadowsocks(link)
	}
	return link
}

// Links rewrites each link.
func (r Rules) Links(links []string) []string {
	if r.Off() || links == nil {
		return links
	}
	out := make([]string, len(links))
	for i, l := range links {
		out[i] = r.Link(l)
	}
	return out
}

// swap is the new host:port for an old one.
func (r Rules) swap(u *url.URL) {
	if port := u.Port(); port != "" {
		u.Host = net.JoinHostPort(r.to, port)
		return
	}
	u.Host = r.to
	if strings.Contains(r.to, ":") {
		u.Host = "[" + r.to + "]"
	}
}

// web replaces the host of a URL; the certificate of the new name is the
// owner's to provide, so nothing else is added.
func (r Rules) web(link string) string {
	u, err := url.Parse(link)
	if err != nil || !r.matches(u.Host) {
		return link
	}
	r.swap(u)
	return u.String()
}

// share handles the uri-shaped protocols.
func (r Rules) share(link, scheme string) string {
	u, err := url.Parse(link)
	if err != nil || !r.matches(u.Host) {
		return link
	}
	old := u.Hostname()
	r.swap(u)
	if net.ParseIP(old) != nil {
		return u.String() // an IP was never the TLS name
	}
	q := u.Query()
	changed := false
	keep := func(key string) {
		if q.Get(key) == "" {
			q.Set(key, old)
			changed = true
		}
	}
	sec := q.Get("security")
	if sec == "tls" || (sec == "" && scheme != "vless") {
		if q.Get("peer") == "" {
			keep("sni")
		}
	}
	switch q.Get("type") {
	case "ws", "httpupgrade", "xhttp", "splithttp", "h2", "http":
		keep("host")
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func decode(s string) ([]byte, bool) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	for _, enc := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, true
		}
	}
	return nil, false
}

// vmess is base64 of a JSON object with the address in "add".
func (r Rules) vmess(link string) string {
	raw, ok := decode(link[len("vmess://"):])
	var m map[string]any
	if !ok || json.Unmarshal(raw, &m) != nil {
		return link
	}
	old, _ := m["add"].(string)
	if !r.matches(old) {
		return link
	}
	m["add"] = r.to
	if net.ParseIP(old) == nil {
		text := func(k string) string { s, _ := m[k].(string); return s }
		if text("tls") == "tls" && text("sni") == "" {
			m["sni"] = old
		}
		switch text("net") {
		case "ws", "h2", "httpupgrade", "xhttp":
			if text("host") == "" {
				m["host"] = old
			}
		}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return link
	}
	return "vmess://" + base64.StdEncoding.EncodeToString(out)
}

// shadowsocks has two shapes: ss://userinfo@host:port and ss://base64(all).
func (r Rules) shadowsocks(link string) string {
	body, name, named := strings.Cut(link[len("ss://"):], "#")
	if !strings.Contains(body, "@") {
		raw, ok := decode(body)
		at := strings.LastIndex(string(raw), "@")
		if !ok || at < 0 {
			return link
		}
		host, port, err := net.SplitHostPort(string(raw)[at+1:])
		if err != nil || !r.matches(host) {
			return link
		}
		out := "ss://" + base64.StdEncoding.EncodeToString([]byte(string(raw)[:at+1]+net.JoinHostPort(r.to, port)))
		if named {
			out += "#" + name
		}
		return out
	}
	u, err := url.Parse(link)
	if err != nil || !r.matches(u.Host) {
		return link
	}
	r.swap(u)
	return u.String()
}

var clashServer = regexp.MustCompile(`(\bserver:[ \t]*["']?)([A-Za-z0-9._\-]+)`)

// Body rewrites a subscription body as a panel serves it: a list of links,
// plain or base64, or a Clash profile (its server addresses).
func (r Rules) Body(body []byte) []byte {
	if r.Off() {
		return body
	}
	text := strings.TrimSpace(string(body))
	if raw, ok := decode(strings.Join(strings.Fields(text), "")); ok && strings.Contains(string(raw), "://") {
		return []byte(base64.StdEncoding.EncodeToString([]byte(r.lines(string(raw)))))
	}
	if clashServer.MatchString(text) {
		return clashServer.ReplaceAllFunc(body, func(m []byte) []byte {
			g := clashServer.FindSubmatch(m)
			if !r.matches(string(g[2])) {
				return m
			}
			return []byte(string(g[1]) + r.to)
		})
	}
	return []byte(r.lines(string(body)))
}

func (r Rules) lines(s string) string {
	parts := strings.Split(s, "\n")
	for i, l := range parts {
		parts[i] = r.Link(strings.TrimRight(l, "\r"))
	}
	return strings.Join(parts, "\n")
}
