package linkaddr

import (
	"net/url"
	"strings"
)

// SameHost reports whether raw, an address or a bare host name, is the host of
// own, the bot's public address. Such a value in a link rule would send
// customers' connections to the bot instead of to the VPN server.
func SameHost(own, raw string) bool {
	o, ok := webURL(own)
	raw = strings.TrimSpace(raw)
	if !ok || raw == "" {
		return false
	}
	host := raw
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		host = u.Host
	}
	return bare(strings.TrimSuffix(host, ".")) == strings.ToLower(o.Hostname())
}

// Unless drops rules whose replacement is own's host.
func (r Rules) Unless(own string) Rules {
	if SameHost(own, r.to) {
		return Rules{}
	}
	return r
}
