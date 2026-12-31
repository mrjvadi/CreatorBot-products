// Package hostline makes the lines of a customer's app from an inbound's own
// share link and the hosts of that inbound: one line per host, an empty field
// keeping what the inbound says. Every value goes through the URL or JSON
// encoder of its format. Pure: randomness and time are parameters.
package hostline

import (
	"net"
	"regexp"
	"strings"
	"unicode"
)

// Rand picks a number in [0, n).
type Rand func(n int) int

// picked is one of the values, or "".
func picked(values []string, pick Rand) string {
	switch len(values) {
	case 0:
		return ""
	case 1:
		return values[0]
	}
	return values[pick(len(values))]
}

const labelLetters = "abcdefghijklmnopqrstuvwxyz0123456789"

// wildcard puts a random label where a * is.
func wildcard(s string, pick Rand) string {
	if !strings.Contains(s, "*") {
		return s
	}
	var b strings.Builder
	for range 8 {
		b.WriteByte(labelLetters[pick(len(labelLetters))])
	}
	return strings.ReplaceAll(s, "*", b.String())
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]{0,62})(\.[A-Za-z0-9_]([A-Za-z0-9_-]{0,62}))*\.?$`)

// isServer reports whether s can be an address, an SNI or a Host header.
func isServer(s string) bool {
	return net.ParseIP(s) != nil || (len(s) <= 253 && hostName.MatchString(s))
}

// clean removes control characters from a text that goes into a link.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == unicode.ReplacementChar {
			return -1
		}
		return r
	}, s)
}

// change is what a host makes different; empty fields keep the inbound's.
type change struct {
	address, sni, host, path, remark string
	port                             int
	security, alpn, fingerprint      string
	insecure                         bool
}

func changeOf(h Host, l link, account Account, pick Rand) change {
	values := account.values(family(l.scheme()), l.transport(), l.address())
	server := func(list []string) string {
		s := wildcard(Expand(picked(list, pick), values), pick)
		s = strings.Trim(strings.TrimSpace(s), "[]")
		if !isServer(s) {
			return ""
		}
		return s
	}
	c := change{address: server(h.Address), sni: server(h.SNI), host: server(h.HostHeader), path: clean(h.Path),
		remark: strings.TrimSpace(clean(Expand(h.Remark, values))), security: h.Security, alpn: strings.Join(h.ALPN, ","),
		fingerprint: h.Fingerprint, insecure: h.AllowInsecure}
	if c.remark == "" {
		// A remark of server variables alone can expand to nothing on
		// this line; the panel's name is never the fallback (LAW-BOT-VPN-11).
		c.remark = NeutralName
	}
	if h.Port > 0 && h.Port <= 65535 {
		c.port = h.Port
	}
	if h.SNIAsHost && c.sni != "" {
		c.host = c.sni
	}
	return c
}
