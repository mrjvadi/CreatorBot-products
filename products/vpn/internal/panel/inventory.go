package panel

import "context"

// ConfigInfo is one thing on a panel an account can join: a 3x-ui inbound, a
// PasarGuard group, a Marzneshin service or a Marzban inbound ("protocol/tag").
type ConfigInfo struct {
	Ref      string
	Title    string
	Detail   string // what is inside, for the admin (inbound tags)
	Protocol string
	Network  string
	Security string
	Port     int
	// Inbounds are what is inside it; empty when the panel does not say.
	Inbounds []Inbound
}

// Inbound is one listener of a config as the panel describes it: what tells
// its share lines apart, and what a host left empty keeps.
type Inbound struct {
	// Key names it inside its config ("" when the config is the inbound).
	Key         string `json:"key"`
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	Network     string `json:"network"`
	Security    string `json:"security"`
	Port        int    `json:"port"`
	Path        string `json:"path"`
	SNI         string `json:"sni"`
	Host        string `json:"host"`
	ALPN        string `json:"alpn"`
	Fingerprint string `json:"fingerprint"`
}

// Inventory is what a panel lists.
type Inventory struct {
	Configs []ConfigInfo
	// Multi: one account can join several configs in one sale.
	Multi bool
}

// Lister is implemented by a driver that can list its configs. A panel without
// it (Hiddify, manual stock) has one implicit config.
type Lister interface {
	ListConfigs(ctx context.Context) (Inventory, error)
}

// ImplicitRef is the reference of the one config of a panel that lists none.
const ImplicitRef = "default"

// TargetsOf is req's configs, or the panel's configured ones.
func TargetsOf(req CreateRequest, configured []string) []string {
	if len(req.Inbounds) > 0 {
		return req.Inbounds
	}
	return configured
}
