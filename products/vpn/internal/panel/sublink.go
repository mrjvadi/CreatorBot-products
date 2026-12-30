package panel

import "context"

// SubState is what a panel software knows about its subscription address.
type SubState string

// The answers of SubSource.
const (
	SubOK      SubState = "ok"      // accounts get a subscription link
	SubOff     SubState = "off"     // the panel's subscription service is switched off, or no address is set
	SubUnknown SubState = "unknown" // the panel could not say
)

// SubSource is implemented by a driver whose subscription links depend on an
// address that may be missing (3x-ui, Hiddify). The others get the link from
// the panel with every account.
type SubSource interface {
	// SubscriptionAddress is the address account links are made from; empty
	// unless the state is SubOK. It never fails a caller.
	SubscriptionAddress(ctx context.Context) (string, SubState)
}

// ConfigSource is implemented by a SubSource that can hand out an account's
// configs when it has no subscription address.
type ConfigSource interface {
	// ServesConfigs reports whether the panel answers for configs.
	ServesConfigs(ctx context.Context) bool
}
