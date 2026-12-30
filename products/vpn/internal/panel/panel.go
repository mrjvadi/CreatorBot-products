// Package panel is the one interface the VPN bot sells through, whatever the
// panel software behind it is. A driver turns these calls into the panel's own
// API; nothing else in the product knows which panel a location lives on.
package panel

import (
	"context"
	"fmt"
	"regexp"
	"time"
)

// Kind names a panel software.
const (
	KindMarzban    = "marzban"
	KindMarzneshin = "marzneshin"
	KindXUI        = "xui"
	KindHiddify    = "hiddify"
	KindPasarguard = "pasarguard"
	KindManual     = "manual"
)

// Status is the state of an account as the panel reports it.
type Status string

// The states a driver may report. Anything a driver does not recognise is
// reported as Disabled, so an unknown state is never sold as working.
const (
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
	StatusExpired  Status = "expired"
	StatusLimited  Status = "limited"
	StatusOnHold   Status = "on_hold" // starts counting at the first connection
)

// User is an account on a panel.
type User struct {
	Username  string
	Status    Status
	DataLimit int64     // bytes; 0 = unlimited
	UsedData  int64     // bytes
	ExpiresAt time.Time // zero = never (or not started yet, see StatusOnHold)
	SubURL    string    // the subscription link, absolute; empty when the panel has none
	Links     []string  // per-protocol links, when the panel returns them
	// OnlineAt is the panel's last-activity time for the account; zero when
	// the panel does not report it (see Caps.Online).
	OnlineAt    time.Time
	DeviceLimit int // simultaneous addresses allowed; 0 = no limit or unknown
}

// CreateRequest is what a new account needs.
type CreateRequest struct {
	Username string
	// Inbounds are the configs this account joins (Config.Inbounds of the
	// same shape); empty means Config.Inbounds.
	Inbounds  []string
	DataLimit int64     // bytes; 0 = unlimited
	ExpiresAt time.Time // zero = never
	// OnHoldDays > 0 makes the account start counting its days at the first
	// connection (Caps.OnHold); ExpiresAt is then ignored. A panel that
	// cannot do it answers ErrUnsupported.
	OnHoldDays int
}

// UpdateRequest changes limits; a nil field is left alone. A pointer to a zero
// time or to 0 bytes means "unlimited".
type UpdateRequest struct {
	DataLimit *int64
	ExpiresAt *time.Time
}

// Panel is a connection to one panel. Methods are safe for concurrent use.
// Errors wrap ErrNotFound, ErrExists, ErrAuth, ErrRejected or ErrUnavailable
// (see errors.go) so callers can decide with errors.Is; they never carry a
// password, token or API key.
type Panel interface {
	// Kind is the Kind… constant of the driver.
	Kind() string
	// Health proves the panel answers and accepts our credentials. A panel
	// that fails it is never sold from.
	Health(ctx context.Context) error
	CreateUser(ctx context.Context, req CreateRequest) (*User, error)
	GetUser(ctx context.Context, username string) (*User, error)
	UpdateUser(ctx context.Context, username string, req UpdateRequest) (*User, error)
	EnableUser(ctx context.Context, username string) error
	DisableUser(ctx context.Context, username string) error
	DeleteUser(ctx context.Context, username string) error
	// ResetUsage sets the account's used traffic back to zero without touching
	// its limits; a renewal calls it so the new volume starts empty. A panel
	// that keeps no usage (manual stock) accepts it and does nothing.
	ResetUsage(ctx context.Context, username string) error
	// ActiveCount is the number of enabled accounts on the panel.
	ActiveCount(ctx context.Context) (int, error)
	// ListUsers returns every account on the panel, for the usage sync. It
	// follows the panel's own paging; an empty panel is an empty slice.
	ListUsers(ctx context.Context) ([]User, error)
}

// usernamePattern is the intersection of what every supported panel accepts:
// lower-case letters, digits and underscore, 3 to 32 long. Using it everywhere
// also keeps a username safe to put into a URL path and into a shell-free log.
var usernamePattern = regexp.MustCompile(`^[a-z0-9_]{3,32}$`)

// CheckUsername reports whether name is safe on every panel.
func CheckUsername(name string) error {
	if !usernamePattern.MatchString(name) {
		return fmt.Errorf("username must be 3-32 of a-z, 0-9, _: %w", ErrRejected)
	}
	return nil
}

// ParseStatus maps the status words panels share. Unknown words are Disabled.
func ParseStatus(s string) Status {
	switch s {
	case "active":
		return StatusActive
	case "expired":
		return StatusExpired
	case "limited":
		return StatusLimited
	case "on_hold":
		return StatusOnHold
	default:
		return StatusDisabled
	}
}
