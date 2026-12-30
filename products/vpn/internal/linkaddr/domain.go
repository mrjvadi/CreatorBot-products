package linkaddr

import (
	"net"
	"net/url"
	"strings"
	"unicode"
)

// DomainURL reports whether raw is an http(s) address on a real domain name:
// something a customer can keep, not an IP address, localhost or a bare
// machine name.
func DomainURL(raw string) bool {
	u, ok := webURL(raw)
	if !ok {
		return false
	}
	h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	dot := strings.LastIndexByte(h, '.')
	if dot < 0 || net.ParseIP(h) != nil || strings.Contains(h, ":") {
		return false
	}
	// A top label starting with a digit is a way of writing an IPv4 address.
	tld := h[dot+1:]
	return tld != "" && tld != "localhost" && tld != "local" && !unicode.IsDigit(rune(tld[0]))
}

// LocalURL reports whether raw points at the machine that reads it, so it is
// useless to anybody else.
func LocalURL(raw string) bool {
	u, ok := webURL(raw)
	if !ok {
		return false
	}
	h := strings.ToLower(u.Hostname())
	ip := net.ParseIP(h)
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || (ip != nil && (ip.IsLoopback() || ip.IsUnspecified()))
}

// IsWeb reports whether raw is an absolute http(s) address with a host.
func IsWeb(raw string) bool {
	_, ok := webURL(raw)
	return ok
}

func webURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return nil, false
	}
	return u, true
}
