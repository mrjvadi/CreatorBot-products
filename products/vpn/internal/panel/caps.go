package panel

import (
	"context"
	"errors"
)

// ErrUnsupported: the panel software has no API for this. Callers check Caps
// first; a driver that is asked anyway answers with this.
var ErrUnsupported = errors.New("panel: not supported by this panel")

// Caps says which power tools a panel software offers. The admin web hides
// what a panel cannot do. The table of what each driver reports, with the
// documentation it rests on, is in README.md.
type Caps struct {
	Online       bool `json:"online"`        // the account's last activity time is read from the panel
	LastSeen     bool `json:"last_seen"`     // same source; kept apart so a panel may give only one
	ConnectedIPs bool `json:"connected_ips"` // IPFor lists the addresses connected now
	ClearIPs     bool `json:"clear_ips"`     // IPs can be cleared
	DeviceLimit  bool `json:"device_limit"`  // a per-account limit of simultaneous addresses
	OnHold       bool `json:"on_hold"`       // an account can start counting at its first connection
	RevokeSub    bool `json:"revoke_sub"`    // the subscription link can be replaced
}

// Capable is implemented by drivers that offer any power tool.
type Capable interface{ Caps() Caps }

// CapsOf is what p can do; a driver without Caps can do none of it.
func CapsOf(p Panel) Caps {
	if c, ok := p.(Capable); ok {
		return c.Caps()
	}
	return Caps{}
}

// IPLister lists the addresses an account is connected from.
type IPLister interface {
	ConnectedIPs(ctx context.Context, username string) ([]string, error)
}

// IPClearer forgets the addresses recorded for an account.
type IPClearer interface {
	ClearIPs(ctx context.Context, username string) error
}

// DeviceLimiter sets how many addresses an account may use at once; 0 = no limit.
type DeviceLimiter interface {
	SetDeviceLimit(ctx context.Context, username string, limit int) error
}

// SubRevoker replaces the account's subscription link; the old one stops working.
type SubRevoker interface {
	RevokeSub(ctx context.Context, username string) (*User, error)
}

// InboundSetter puts an existing account into these configs
// (CreateRequest.Inbounds' shape). A panel that can only add, adds.
type InboundSetter interface {
	SetInbounds(ctx context.Context, username string, inbounds []string) error
}
