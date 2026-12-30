package panel

import (
	"encoding/json"
	"strconv"
	"strings"
)

// XrayInbound reads one inbound of an Xray configuration; its Key and Name are
// the tag.
func XrayInbound(raw json.RawMessage) (Inbound, bool) {
	var doc struct {
		Tag      string          `json:"tag"`
		Protocol string          `json:"protocol"`
		Port     json.RawMessage `json:"port"`
		Stream   json.RawMessage `json:"streamSettings"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Tag == "" {
		return Inbound{}, false
	}
	in := Inbound{Key: doc.Tag, Name: doc.Tag, Protocol: doc.Protocol}
	// a port range or an environment reference leaves it unknown
	if n, err := strconv.Atoi(strings.Trim(string(doc.Port), `"`)); err == nil && n > 0 && n <= 65535 {
		in.Port = n
	}
	XrayStream(doc.Stream, &in)
	return in, true
}

type xrayPath struct {
	Path        string          `json:"path"`
	Host        json.RawMessage `json:"host"`
	ServiceName string          `json:"serviceName"`
}

type xrayTLS struct {
	ServerName  string   `json:"serverName"`
	ServerNames []string `json:"serverNames"`
	ALPN        []string `json:"alpn"`
	Fingerprint string   `json:"fingerprint"`
}

type xrayStream struct {
	Network  string    `json:"network"`
	Security string    `json:"security"`
	TLS      xrayTLS   `json:"tlsSettings"`
	Reality  xrayTLS   `json:"realitySettings"`
	WS       *xrayPath `json:"wsSettings"`
	GRPC     *xrayPath `json:"grpcSettings"`
	Upgrade  *xrayPath `json:"httpupgradeSettings"`
	XHTTP    *xrayPath `json:"xhttpSettings"`
}

// XrayStream reads Xray's streamSettings, which some panels send as an object
// and some as a string holding one, into in.
func XrayStream(raw json.RawMessage, in *Inbound) {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		raw = json.RawMessage(text)
	}
	var s xrayStream
	_ = json.Unmarshal(raw, &s) // none: an inbound without stream settings
	in.Network, in.Security = s.Network, s.Security
	for _, t := range []*xrayPath{s.WS, s.GRPC, s.Upgrade, s.XHTTP} {
		if t != nil {
			in.Path = t.Path
			if t.ServiceName != "" {
				in.Path = t.ServiceName
			}
			_ = json.Unmarshal(t.Host, &in.Host) // only a single name is shown
		}
	}
	tls := s.TLS
	if s.Security == "reality" {
		tls = s.Reality
	}
	in.SNI, in.ALPN, in.Fingerprint = tls.ServerName, strings.Join(tls.ALPN, ","), tls.Fingerprint
	if in.SNI == "" && len(tls.ServerNames) > 0 {
		in.SNI = tls.ServerNames[0]
	}
}
