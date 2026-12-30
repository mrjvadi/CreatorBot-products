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
}

// Inbound is one inbound of a service's configs and its hosts. An empty
// Protocol or Network means the panel did not say.
type Inbound struct {
	Protocol, Network, Security, Path string
	Port                              int
	Hosts                             []Host
}
