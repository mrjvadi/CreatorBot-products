package hostline

import (
	"slices"
	"strings"
	"unicode"
)

// Sizes a host may have.
const (
	maxRemark  = 200
	maxAddress = 256
	maxNames   = 1000
	maxPath    = 512
)

// The choices a host offers.
func Statuses() []string { return []string{"active", "disabled", "expired", "limited", "on_hold"} }

// Securities are how a host may connect ("" keeps the inbound's).
func Securities() []string { return []string{"", "none", "tls", "reality"} }

// ALPNs are the protocols a host may offer.
func ALPNs() []string { return []string{"h3", "h2", "http/1.1"} }

// Fingerprints are the browser shapes a host may ask for.
func Fingerprints() []string {
	return []string{"", "chrome", "firefox", "safari", "ios", "android", "edge", "360", "qq", "random", "randomized"}
}

func hasControl(s string) bool { return strings.IndexFunc(s, unicode.IsControl) >= 0 }

// serverPattern accepts a name or address, possibly with * and, where
// variables are allowed, the server's address variables.
func serverPattern(s string, variables bool) bool {
	if variables {
		s = Expand(s, map[string]string{"SERVER_IP": "192.0.2.1", "SERVER_IPV6": "2001:db8::1", "USERNAME": "user"})
	}
	return isServer(strings.Trim(strings.ReplaceAll(s, "*", "a"), "[]"))
}

func names(list []string, limit int, variables bool) bool {
	total := 0
	for _, s := range list {
		total += len(s)
		if !serverPattern(s, variables) {
			return false
		}
	}
	return total <= limit
}

func within(values, allowed []string) bool {
	return !slices.ContainsFunc(values, func(v string) bool { return !slices.Contains(allowed, v) })
}

// Check names the first field of h that may not be stored; "" when every field
// is in order.
func Check(h Host) string {
	if h.Display {
		if _, bad := ServerVariable(h.Remark); bad {
			return "remark"
		}
	}
	bad := []struct {
		field string
		wrong bool
	}{
		{"remark", strings.TrimSpace(h.Remark) == "" || len([]rune(h.Remark)) > maxRemark || hasControl(h.Remark)},
		{"address", !names(h.Address, maxAddress, true)},
		{"port", h.Port < 0 || h.Port > 65535},
		{"sni", !names(h.SNI, maxNames, false)},
		{"host_header", !names(h.HostHeader, maxNames, false)},
		{"path", len(h.Path) > maxPath || hasControl(h.Path)},
		{"security", !slices.Contains(Securities(), h.Security)},
		{"alpn", !within(h.ALPN, ALPNs())},
		{"fingerprint", !slices.Contains(Fingerprints(), h.Fingerprint)},
		{"status", !within(h.Status, Statuses())},
	}
	for _, b := range bad {
		if b.wrong {
			return b.field
		}
	}
	return ""
}
