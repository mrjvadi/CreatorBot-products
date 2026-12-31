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
// per host. A line that cannot be tied to one inbound, and a line of a kind
// hosts cannot rewrite, keeps its connection fields and takes the owner's
// name where that name is certain, else a neutral name: the panel's name is
// never served where a real host exists (LAW-BOT-VPN-11).
func Rewrite(links []string, inbounds []Inbound, account Account, pick Rand) []string {
	out, _ := RewriteChecked(links, inbounds, account, pick)
	return out
}

// RewriteChecked is Rewrite, also saying whether some line's name could not
// be told for certain, so the caller can warn the owner.
func RewriteChecked(links []string, inbounds []Inbound, account Account, pick Rand) ([]string, bool) {
	groups := map[string]*group{}
	keys := make([]string, len(links))
	named := map[int]string{}
	uncertain := false
	for i, raw := range links {
		l, ok := parse(raw)
		if IsInfo(raw) {
			continue
		}
		if !ok {
			// A line that cannot be read still must not carry the
			// panel's name where a real host exists (LAW-BOT-VPN-11).
			if anyRealHost(inbounds, account) {
				named[i], uncertain = neutralLine(raw), true
			}
			continue
		}
		at := bind(l, inbounds)
		if _, opaque := l.(opaque); opaque || at < 0 {
			var fits []Inbound
			if at >= 0 {
				fits = []Inbound{inbounds[at]}
			} else {
				for _, in := range inbounds {
					if possible(l, in) {
						fits = append(fits, in)
					}
				}
			}
			line, unsure := renamed(raw, l, fits, inbounds, account)
			named[i], uncertain = line, uncertain || unsure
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
	out := emit(links, keys, groups, named, account, pick)
	// A display host whose inbound gave no tied line still stands beside the
	// real lines; alone it is never served (LAW-BOT-VPN-09).
	real := false
	for _, l := range out {
		scheme, _, found := strings.Cut(l, "://")
		if found && !IsInfo(l) && slices.Contains([]string{"vless", "vmess", "trojan", "ss", "ssr",
			"hysteria", "hysteria2", "hy2", "tuic", "wireguard", "wg", "socks", "socks5"}, strings.ToLower(scheme)) {
			real = true // any share link, even one hosts cannot rewrite
		}
	}
	if real {
		seen := map[int64]bool{}
		for _, g := range groups {
			for _, h := range g.hosts {
				if h.Display {
					seen[h.ID] = true
				}
			}
		}
		for _, in := range inbounds {
			for _, h := range visible(in.Hosts, account.Status) {
				if h.Display && !seen[h.ID] {
					seen[h.ID] = true
					out = append(out, DisplayLink(h, account))
				}
			}
		}
	}
	return out, uncertain
}

type group struct {
	base  link
	hosts []Host
	done  bool
}

func emit(links, keys []string, groups map[string]*group, named map[int]string, account Account, pick Rand) []string {
	out := []string{}
	shown := map[int64]bool{} // each display host once, however many groups its inbound makes
	for i, raw := range links {
		g := groups[keys[i]]
		switch {
		case g == nil:
			if line, ok := named[i]; ok {
				raw = line
			}
			out = append(out, raw)
		case !g.done:
			g.done = true
			// Display hosts stand beside the real lines; they never replace
			// them, so with only display hosts the panel line stays.
			real := false
			for _, h := range g.hosts {
				real = real || !h.Display
			}
			if !real {
				out = append(out, raw)
			}
			for _, h := range g.hosts {
				if h.Display {
					if !shown[h.ID] {
						shown[h.ID] = true
						out = append(out, DisplayLink(h, account))
					}
				} else {
					out = append(out, g.base.with(h, account, pick))
				}
			}
		case !slices.ContainsFunc(g.hosts, func(h Host) bool { return !h.Display }):
			out = append(out, raw)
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
	if _, opaque := l.(opaque); opaque {
		return "" // a host cannot make a line of this kind
	}
	return l.with(h, account, pick)
}

func family(protocol string) string {
	switch p := strings.ToLower(protocol); p {
	case "hy2", "hysteria", "hysteria2":
		return "hysteria2"
	case "ss", "shadowsocks":
		return "shadowsocks"
	case "wg", "wireguard":
		return "wireguard"
	case "socks", "socks5":
		return "socks"
	case "ssr", "shadowsocksr":
		return "ssr"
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

// transportOf is a line's transport; shadowsocks, hysteria and the kinds
// hosts cannot rewrite do not say one.
func transportOf(l link) string {
	if f := family(l.scheme()); f == "shadowsocks" || f == "hysteria2" || f == "wireguard" || f == "socks" || f == "ssr" {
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
