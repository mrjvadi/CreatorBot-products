package hostline

// Host makes one more line in the customer's app for an inbound. An empty
// field keeps the inbound's own value. Hosts live in this product only: no
// panel is ever asked for or told about them.
type Host struct {
	ID            int64    `json:"id"`
	Remark        string   `json:"remark"`
	Address       []string `json:"address"`
	Port          int      `json:"port"` // 0: the inbound's
	SNI           []string `json:"sni"`
	HostHeader    []string `json:"host_header"`
	Path          string   `json:"path"`
	Security      string   `json:"security"` // "" (as the inbound), none, tls, reality
	ALPN          []string `json:"alpn"`
	Fingerprint   string   `json:"fingerprint"`
	AllowInsecure bool     `json:"allow_insecure"`
	SNIAsHost     bool     `json:"sni_as_host"`
	Enabled       bool     `json:"enabled"`
	Status        []string `json:"status"` // account states it is shown to; empty = all
	// Display is a demo host (LAW-BOT-VPN-09): it makes its own VLESS line
	// to 127.0.0.1:1 beside the real lines and connects nowhere.
	Display bool `json:"display"`
}

// Normalized forces a display host to its local address and clears every
// other connection field, whatever was sent (LAW-BOT-VPN-09).
func (h Host) Normalized() Host {
	if !h.Display {
		return h
	}
	h.Address = []string{InfoHost}
	h.Port = InfoPort
	h.SNI, h.HostHeader, h.ALPN = []string{}, []string{}, []string{}
	h.Path, h.Security, h.Fingerprint = "", "", ""
	h.AllowInsecure, h.SNIAsHost = false, false
	return h
}

// Inbound is one inbound of a service's configs and its hosts. An empty
// Protocol or Network means the panel did not say.
type Inbound struct {
	Protocol, Network, Security, Path string
	Port                              int
	Hosts                             []Host
}
