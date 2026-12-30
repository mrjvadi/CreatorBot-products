package hostline

import (
	"slices"
	"strconv"
	"strings"
)

// A panel's lines do not say which inbound they are from, and its own hosts
// may have changed their address, port, security or path. What a host cannot
// change is the protocol and the transport; the rest only break a tie.

// Rewrite makes the lines of an account. For each inbound with a host on for
// this account, one of its lines is the base and its lines are replaced by one
// per host; every other line stays as the panel gave it, and so does a line
// that cannot be tied to one inbound.
func Rewrite(links []string, inbounds []Inbound, account Account, pick Rand) []string {
	groups := map[string]*group{}
	keys := make([]string, len(links))
	for i, raw := range links {
		l, ok := parse(raw)
		if !ok {
			continue
		}
		at := bind(l, inbounds)
		if at < 0 {
			continue
		}
		hosts := visible(inbounds[at].Hosts, account.Status)
		if len(hosts) == 0 {
			continue
		}
		// an inbound whose kind the panel did not say can stand for several kinds of line
		key := strconv.Itoa(at) + "|" + family(l.scheme()) + "|" + transportOf(l)
		keys[i] = key
		g := groups[key]
		if g == nil {
			g = &group{base: l, hosts: hosts}
			groups[key] = g
		} else if l.port() == inbounds[at].Port && g.base.port() != inbounds[at].Port {
			g.base = l
		}
	}
	return emit(links, keys, groups, account, pick)
}

type group struct {
	base  link
	hosts []Host
	done  bool
}

func emit(links, keys []string, groups map[string]*group, account Account, pick Rand) []string {
	out := []string{}
	for i, raw := range links {
		g := groups[keys[i]]
		switch {
		case g == nil:
			out = append(out, raw)
		case !g.done:
			g.done = true
			for _, h := range g.hosts {
				out = append(out, g.base.with(h, account, pick))
			}
		}
	}
	return out
}

// Line is the link one host makes of an inbound's link; "" when the link is
// of a kind that cannot be read.
func Line(base string, h Host, account Account, pick Rand) string {
	l, ok := parse(base)
	if !ok {
		return ""
	}
	return l.with(h, account, pick)
}

func family(protocol string) string {
	switch p := strings.ToLower(protocol); p {
	case "hy2", "hysteria", "hysteria2":
		return "hysteria2"
	case "ss", "shadowsocks":
		return "shadowsocks"
	default:
		return p
	}
}

func network(name string) string {
	switch n := strings.ToLower(name); n {
	case "", "raw", "tcp":
		return "tcp"
	case "splithttp":
		return "xhttp"
	case "h2":
		return "http"
	default:
		return n
	}
}

// transportOf is a line's transport; shadowsocks and hysteria do not say one.
func transportOf(l link) string {
	if f := family(l.scheme()); f == "shadowsocks" || f == "hysteria2" {
		return ""
	}
	return network(l.transport())
}

// possible reports whether a line can be from in.
func possible(l link, in Inbound) bool {
	if in.Protocol != "" && family(in.Protocol) != family(l.scheme()) {
		return false
	}
	t := transportOf(l)
	return t == "" || in.Network == "" || network(in.Network) == t
}

// likeness counts what a line shares with in of the things a panel host can change.
func likeness(l link, in Inbound) int {
	n := 0
	if in.Port > 0 && l.port() == in.Port {
		n += 4
	}
	if in.Path != "" && l.path() == in.Path {
		n += 2
	}
	if in.Security != "" && security(l.security()) == security(in.Security) {
		n++
	}
	return n
}

func security(s string) string {
	if s == "none" {
		return ""
	}
	return s
}

// bind is the index of the one inbound a line is from, -1 when that cannot be
// told. Where an inbound the panel said nothing about competes, it cannot.
func bind(l link, inbounds []Inbound) int {
	var fits []int
	for i, in := range inbounds {
		if possible(l, in) {
			fits = append(fits, i)
		}
	}
	if len(fits) == 1 {
		return fits[0]
	}
	best, score, tie := -1, 0, false
	for _, i := range fits {
		if inbounds[i].Protocol == "" {
			return -1
		}
		switch n := likeness(l, inbounds[i]); {
		case n > score:
			best, score, tie = i, n, false
		case n == score:
			tie = true
		}
	}
	if tie {
		return -1
	}
	return best
}

func visible(hosts []Host, status string) []Host {
	var out []Host
	for _, h := range hosts {
		if h.Enabled && (len(h.Status) == 0 || slices.Contains(h.Status, status)) {
			out = append(out, h)
		}
	}
	return out
}
