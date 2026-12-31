package hostline

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
)

// NeutralName stands where a real host exists but its name cannot be told
// for certain: the panel's name is never the fallback (LAW-BOT-VPN-11).
const NeutralName = "VPN"

// expandedName is a host remark as the customer reads it, with account
// variables only: a rename never learns the panel's address from the line.
func expandedName(remark string, l link, account Account) string {
	values := account.values(family(l.scheme()), transportOf(l), "")
	name := strings.TrimSpace(clean(Expand(remark, values)))
	if runes := []rune(name); len(runes) > maxRemark {
		name = strings.TrimSpace(string(runes[:maxRemark]))
	}
	if name == "" {
		return NeutralName
	}
	return name
}

// renameOnly changes only the name a customer's app shows for a line; every
// connection field stays exactly as the panel gave it (LAW-BOT-VPN-11).
// ok is false when the name cannot be changed safely, as in an SSR body
// that does not decode: no fake fragment is made then.
func renameOnly(l link, name string) (string, bool) {
	switch t := l.(type) {
	case uri:
		u := t.u
		u.Fragment, u.RawFragment = name, ""
		return u.String(), true
	case vmess:
		m := map[string]any{}
		for k, v := range t.m {
			m[k] = v
		}
		m["ps"] = name
		out, err := json.Marshal(m)
		if err != nil {
			return "", false
		}
		return "vmess://" + base64.StdEncoding.EncodeToString(out), true
	case shadowsocks:
		out := "ss://" + t.user + "@" + hostPort(change{}, t)
		if t.packed {
			out = "ss://" + base64.StdEncoding.EncodeToString([]byte(t.user+"@"+hostPort(change{}, t)))
		}
		if t.query != "" {
			out += "?" + t.query
		}
		return out + "#" + url.PathEscape(name), true
	case opaque:
		if t.scheme_ == "ssr" {
			return renameSSR(t.raw, name)
		}
		body, _, _ := strings.Cut(t.raw, "#")
		return body + "#" + url.PathEscape(name), true
	}
	return "", false
}

// renameSSR changes the remarks inside an SSR body, validated by decoding
// it first and keeping every other part as written.
func renameSSR(raw, name string) (string, bool) {
	body, _, _ := strings.Cut(raw[len("ssr://"):], "#")
	dec, ok := decode64(body)
	if !ok {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.URLEncoding} {
			if b, err := enc.DecodeString(body); err == nil {
				dec, ok = b, true
				break
			}
		}
	}
	if !ok {
		return "", false
	}
	main, query, _ := strings.Cut(string(dec), "/?")
	if strings.Count(main, ":") < 5 {
		return "", false
	}
	var params []string
	for _, p := range strings.Split(query, "&") {
		if p != "" && !strings.HasPrefix(p, "remarks=") && !strings.HasPrefix(p, "group=") {
			params = append(params, p)
		}
	}
	params = append(params, "remarks="+base64.RawURLEncoding.EncodeToString([]byte(name)))
	return "ssr://" + base64.RawURLEncoding.EncodeToString([]byte(main+"/?"+strings.Join(params, "&"))), true
}

// certainName is the one name the real hosts of inbounds agree on for a
// line. anyReal says a real host exists at all; certain is false when the
// name cannot be told, as when a possible inbound has no real host or the
// hosts name it differently.
func certainName(inbounds []Inbound, l link, account Account) (name string, certain, anyReal bool) {
	certain = len(inbounds) > 0
	for _, in := range inbounds {
		real := false
		for _, h := range visible(in.Hosts, account.Status) {
			if h.Display {
				continue
			}
			real, anyReal = true, true
			if got := expandedName(h.Remark, l, account); name == "" {
				name = got
			} else if got != name {
				certain = false
			}
		}
		if !real {
			certain = false
		}
	}
	return name, certain && name != "", anyReal
}

// renamed is a line carrying the owner's name where that name is certain,
// the neutral name where a real host exists but its name is not, and the
// line as given where no real host exists. uncertain tells the caller to
// warn the owner; the line itself is never dropped (LAW-BOT-VPN-11).
func renamed(raw string, l link, fits, all []Inbound, account Account) (string, bool) {
	name, certain, anyReal := certainName(fits, l, account)
	if !anyReal {
		// A real host exists somewhere, but not on an inbound this line
		// can be from: its name is not certain, never the panel's.
		if _, _, elsewhere := certainName(all, l, account); !elsewhere {
			return raw, false
		}
		certain = false
	}
	if !certain {
		name = NeutralName
	}
	out, ok := renameOnly(l, name)
	if !ok {
		return neutralLine(raw), true
	}
	return out, !certain
}

// neutralLine is a line that cannot be renamed safely, carrying the
// neutral name in its fragment and nothing of the panel's name there.
func neutralLine(raw string) string {
	body, _, _ := strings.Cut(raw, "#")
	return body + "#" + NeutralName
}

// anyRealHost says whether any inbound has an enabled real host for the
// account's status.
func anyRealHost(inbounds []Inbound, account Account) bool {
	for _, in := range inbounds {
		for _, h := range visible(in.Hosts, account.Status) {
			if !h.Display {
				return true
			}
		}
	}
	return false
}
