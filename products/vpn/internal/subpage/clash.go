// Package subpage is the public face of a service: the branded page, the
// subscription feed with its standard headers, and the Clash/Meta profile
// built from the links of the common protocols.
//
// Everything here is read-only and public: the only credential is the
// unguessable token in the URL, and nothing it produces carries a panel
// address, login or API key.
package subpage

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// kv is one key of a YAML map; slices keep the order stable for tests and diffs.
type kv struct {
	K string
	V any
}

// ClashResult is a profile and how many links could not be expressed in it.
type ClashResult struct {
	YAML    string
	Proxies int
	Skipped int
}

// ClashProfile builds a Clash/Meta (mihomo) profile from share links. Links of
// a protocol it does not know, or with a transport it cannot express, are
// skipped and counted; none of their content is kept.
func ClashProfile(links []string) ClashResult {
	var proxies [][]kv
	names := map[string]bool{"Proxy": true, "Auto": true, "DIRECT": true, "REJECT": true}
	res := ClashResult{}
	for _, l := range links {
		p, ok := linkToProxy(strings.TrimSpace(l))
		if !ok {
			if strings.TrimSpace(l) != "" {
				res.Skipped++
			}
			continue
		}
		p[0].V = unique(names, p[0].V.(string))
		proxies = append(proxies, p)
	}
	res.Proxies = len(proxies)
	res.YAML = profileYAML(proxies)
	return res
}

// unique returns name, or name with a number, so that no two proxies (or a
// proxy and a group) share one: Clash refuses such a profile.
func unique(taken map[string]bool, name string) string {
	out := name
	for n := 2; taken[out]; n++ {
		out = name + " " + strconv.Itoa(n)
	}
	taken[out] = true
	return out
}

func profileYAML(proxies [][]kv) string {
	var b bytes.Buffer
	b.WriteString("mixed-port: 7890\nallow-lan: false\nmode: rule\nlog-level: info\nipv6: false\n")
	if len(proxies) == 0 {
		b.WriteString("proxies: []\nproxy-groups: []\nrules:\n  - MATCH,DIRECT\n")
		return b.String()
	}
	b.WriteString("proxies:\n")
	// A display line connects to nothing: nothing may pick it by itself, so it
	// is only in the manual group, after the real ones.
	var nm, shown []string
	for _, p := range proxies {
		if isShown(p) {
			shown = append(shown, p[0].V.(string))
		} else {
			nm = append(nm, p[0].V.(string))
		}
		writeMap(&b, "  - ", "    ", p)
	}
	if len(nm) == 0 {
		b.WriteString("proxy-groups:\n")
		writeMap(&b, "  - ", "    ", []kv{{"name", "Proxy"}, {"type", "select"}, {"proxies", append([]string{"DIRECT"}, shown...)}})
		b.WriteString("rules:\n  - MATCH,Proxy\n")
		return b.String()
	}
	b.WriteString("proxy-groups:\n")
	writeMap(&b, "  - ", "    ", []kv{{"name", "Proxy"}, {"type", "select"}, {"proxies", slices.Concat([]string{"Auto"}, nm, shown)}})
	writeMap(&b, "  - ", "    ", []kv{{"name", "Auto"}, {"type", "url-test"}, {"proxies", nm},
		{"url", "http://www.gstatic.com/generate_204"}, {"interval", 300}, {"tolerance", 50}})
	b.WriteString("rules:\n  - MATCH,Proxy\n")
	return b.String()
}

func scalar(v any) string {
	switch x := v.(type) {
	case string:
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		_ = enc.Encode(strings.Map(printable, x)) // a JSON string is a valid YAML double-quoted scalar
		return strings.TrimSpace(b.String())
	case bool:
		return strconv.FormatBool(x)
	case int:
		return strconv.Itoa(x)
	}
	return `""`
}

// printable drops control characters: YAML refuses them.
func printable(r rune) rune {
	if unicode.IsControl(r) {
		return -1
	}
	return r
}

func writeMap(b *bytes.Buffer, first, indent string, m []kv) {
	for i, e := range m {
		pre := indent
		if i == 0 {
			pre = first
		}
		switch v := e.V.(type) {
		case []kv:
			b.WriteString(pre + e.K + ":\n")
			writeMap(b, indent+"  ", indent+"  ", v)
		case []string:
			parts := make([]string, len(v))
			for j, s := range v {
				parts[j] = scalar(s)
			}
			b.WriteString(pre + e.K + ": [" + strings.Join(parts, ", ") + "]\n")
		default:
			b.WriteString(pre + e.K + ": " + scalar(v) + "\n")
		}
	}
}

func linkToProxy(l string) ([]kv, bool) {
	switch {
	case strings.HasPrefix(l, "vless://"):
		return vlessProxy(l)
	case strings.HasPrefix(l, "vmess://"):
		return vmessProxy(l)
	case strings.HasPrefix(l, "trojan://"):
		return trojanProxy(l)
	case strings.HasPrefix(l, "ss://"):
		return ssProxy(l)
	}
	return nil, false
}

// shared holds what vless and trojan links say in a query.
type shared struct {
	network, host, path, service, sni, fp, alpn string
	tls, reality, insecure                      bool
	pbk, sid, flow                              string
}

func readQuery(q url.Values, defaultTLS bool) shared {
	s := shared{network: q.Get("type"), host: q.Get("host"), path: q.Get("path"), service: q.Get("serviceName"),
		sni: q.Get("sni"), fp: q.Get("fp"), alpn: q.Get("alpn"), pbk: q.Get("pbk"), sid: q.Get("sid"), flow: q.Get("flow")}
	if s.network == "" {
		s.network = "tcp"
	}
	switch q.Get("security") {
	case "tls":
		s.tls = true
	case "reality":
		s.tls, s.reality = true, true
	case "":
		s.tls = defaultTLS
	}
	s.insecure = q.Get("allowInsecure") == "1" || q.Get("insecure") == "1"
	if s.sni == "" {
		s.sni = q.Get("peer")
	}
	return s
}

// transport turns a network into Clash options; ok is false for one Clash cannot express.
func (s shared) transport() (network string, opts []kv, ok bool) {
	switch s.network {
	case "tcp", "raw":
		return "tcp", nil, true
	case "ws":
		o := []kv{{"path", pathOr(s.path)}}
		if s.host != "" {
			o = append(o, kv{"headers", []kv{{"Host", s.host}}})
		}
		return "ws", []kv{{"ws-opts", o}}, true
	case "httpupgrade":
		o := []kv{{"path", pathOr(s.path)}, {"v2ray-http-upgrade", true}}
		if s.host != "" {
			o = append(o, kv{"headers", []kv{{"Host", s.host}}})
		}
		return "ws", []kv{{"ws-opts", o}}, true
	case "grpc":
		return "grpc", []kv{{"grpc-opts", []kv{{"grpc-service-name", s.service}}}}, true
	case "h2", "http":
		o := []kv{{"path", pathOr(s.path)}}
		if s.host != "" {
			o = append(o, kv{"host", strings.Split(s.host, ",")})
		}
		return "h2", []kv{{"h2-opts", o}}, true
	}
	return "", nil, false
}

func pathOr(p string) string {
	if p == "" {
		return "/"
	}
	return p
}

func (s shared) tlsFields(m []kv, servername string) []kv {
	if !s.tls {
		return m
	}
	m = append(m, kv{"tls", true})
	if s.sni != "" {
		m = append(m, kv{servername, s.sni})
	}
	return s.tlsOptions(m)
}

// tlsOptions are the TLS keys every protocol shares.
func (s shared) tlsOptions(m []kv) []kv {
	if s.fp != "" {
		m = append(m, kv{"client-fingerprint", s.fp})
	}
	if s.alpn != "" {
		m = append(m, kv{"alpn", strings.Split(s.alpn, ",")})
	}
	if s.insecure {
		m = append(m, kv{"skip-cert-verify", true})
	}
	if s.reality {
		m = append(m, kv{"reality-opts", []kv{{"public-key", s.pbk}, {"short-id", s.sid}}})
	}
	return m
}

func parseURL(l string) (*url.URL, int, bool) {
	u, err := url.Parse(l)
	if err != nil || u.Hostname() == "" {
		return nil, 0, false
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return nil, 0, false
	}
	return u, port, true
}

func fragName(u *url.URL, def string) string {
	if n := strings.TrimSpace(u.Fragment); n != "" {
		return n
	}
	return def
}

func vlessProxy(l string) ([]kv, bool) {
	u, port, ok := parseURL(l)
	if !ok || u.User == nil || u.User.Username() == "" {
		return nil, false
	}
	q := u.Query()
	if enc := q.Get("encryption"); (enc != "" && enc != "none") || q.Get("headerType") == "http" {
		return nil, false
	}
	s := readQuery(q, false)
	nw, opts, ok := s.transport()
	if !ok {
		return nil, false
	}
	m := []kv{{"name", fragName(u, u.Hostname())}, {"type", "vless"}, {"server", u.Hostname()}, {"port", port},
		{"uuid", u.User.Username()}, {"network", nw}, {"udp", true}}
	if s.flow != "" {
		m = append(m, kv{"flow", s.flow})
	}
	m = s.tlsFields(m, "servername")
	return append(m, opts...), true
}

func trojanProxy(l string) ([]kv, bool) {
	u, port, ok := parseURL(l)
	if !ok || u.User == nil || u.User.Username() == "" {
		return nil, false
	}
	q := u.Query()
	s := readQuery(q, true) // trojan is TLS unless the link says otherwise
	if !s.tls || q.Get("headerType") == "http" {
		return nil, false // Clash cannot speak trojan without TLS
	}
	nw, opts, ok := s.transport()
	if !ok {
		return nil, false
	}
	m := []kv{{"name", fragName(u, u.Hostname())}, {"type", "trojan"}, {"server", u.Hostname()}, {"port", port},
		{"password", u.User.Username()}, {"network", nw}, {"udp", true}}
	if s.sni != "" {
		m = append(m, kv{"sni", s.sni}) // trojan has no tls flag, only sni
	}
	return append(s.tlsOptions(m), opts...), true
}

// anyString reads a JSON value that vmess exporters write as a string or a number.
func anyString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatInt(int64(x), 10)
	}
	return ""
}

func decodeB64(s string) ([]byte, bool) {
	s = strings.TrimSpace(s)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, true
		}
	}
	return nil, false
}

// vmessShared reads the transport and TLS fields of a vmess JSON.
func vmessShared(j map[string]any) shared {
	s := shared{network: anyString(j["net"]), host: anyString(j["host"]), path: anyString(j["path"]),
		service: anyString(j["path"]), sni: anyString(j["sni"]), fp: anyString(j["fp"]), alpn: anyString(j["alpn"]),
		tls: anyString(j["tls"]) == "tls"}
	if s.network == "" {
		s.network = "tcp"
	}
	if s.sni == "" {
		s.sni = s.host
	}
	return s
}

func vmessProxy(l string) ([]kv, bool) {
	raw, ok := decodeB64(strings.TrimPrefix(l, "vmess://"))
	if !ok {
		return nil, false
	}
	var j map[string]any
	if json.Unmarshal(raw, &j) != nil {
		return nil, false
	}
	host, id := anyString(j["add"]), anyString(j["id"])
	port, err := strconv.Atoi(anyString(j["port"]))
	if host == "" || id == "" || err != nil || port < 1 || port > 65535 {
		return nil, false
	}
	if anyString(j["type"]) == "http" {
		return nil, false // tcp with http obfuscation
	}
	s := vmessShared(j)
	nw, opts, ok := s.transport()
	if !ok {
		return nil, false
	}
	aid, _ := strconv.Atoi(anyString(j["aid"]))
	cipher := anyString(j["scy"])
	if cipher == "" {
		cipher = "auto"
	}
	name := strings.TrimSpace(anyString(j["ps"]))
	if name == "" {
		name = host
	}
	m := []kv{{"name", name}, {"type", "vmess"}, {"server", host}, {"port", port}, {"uuid", id},
		{"alterId", aid}, {"cipher", cipher}, {"network", nw}, {"udp", true}}
	m = s.tlsFields(m, "servername")
	return append(m, opts...), true
}

func ssProxy(l string) ([]kv, bool) {
	rest := strings.TrimPrefix(l, "ss://")
	name := ""
	if i := strings.IndexByte(rest, '#'); i >= 0 {
		n, err := url.PathUnescape(rest[i+1:])
		if err != nil {
			n = rest[i+1:]
		}
		name, rest = strings.TrimSpace(n), rest[:i]
	}
	if strings.Contains(rest, "?") {
		return nil, false // a plugin: not expressed here
	}
	userinfo, hostport, ok := splitSS(rest)
	if !ok {
		return nil, false
	}
	method, pass, ok := strings.Cut(userinfo, ":")
	if !ok || method == "" || pass == "" {
		return nil, false
	}
	u, port, ok := parseURL("ss://" + hostport)
	if !ok {
		return nil, false
	}
	if name == "" {
		name = u.Hostname()
	}
	return []kv{{"name", name}, {"type", "ss"}, {"server", u.Hostname()}, {"port", port},
		{"cipher", method}, {"password", pass}, {"udp", true}}, true
}

// splitSS separates "method:password" from "host:port" in either ss form: a
// plain or base64 user part, or everything in one base64 (legacy).
func splitSS(rest string) (userinfo, hostport string, ok bool) {
	at := strings.LastIndexByte(rest, '@')
	if at < 0 {
		dec, ok := decodeB64(rest)
		if i := bytes.LastIndexByte(dec, '@'); ok && i >= 0 {
			return string(dec[:i]), string(dec[i+1:]), true
		}
		return "", "", false
	}
	userinfo, hostport = rest[:at], rest[at+1:]
	if dec, ok := decodeB64(userinfo); ok && bytes.IndexByte(dec, ':') > 0 {
		return string(dec), hostport, true
	}
	if un, err := url.PathUnescape(userinfo); err == nil {
		userinfo = un
	}
	return userinfo, hostport, true
}

// ParseLinks extracts share links from an upstream subscription body: plain
// lines, or the same lines base64-encoded as most panels serve them.
func ParseLinks(body []byte) []string {
	text := strings.TrimSpace(string(body))
	if !strings.Contains(text, "://") {
		if dec, ok := decodeB64(strings.Join(strings.Fields(text), "")); ok {
			text = string(dec)
		}
	}
	var out []string
	for _, ln := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		if ln = strings.TrimSpace(ln); strings.Contains(ln, "://") {
			out = append(out, ln)
		}
	}
	return out
}

// IsClashYAML reports whether a body is already a Clash profile.
func IsClashYAML(body []byte) bool {
	t := string(body)
	return strings.HasPrefix(t, "proxies:") || strings.Contains(t, "\nproxies:") || strings.Contains(t, "\nproxy-groups:")
}
