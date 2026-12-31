// Package domain holds the product's own records. Every record carries
// InstanceID: one bot instance (one customer's seller bot) never sees or
// touches another instance's channels, plans, orders or subscribers.
// Money itself is NOT stored here as a balance: subscription money goes
// directly to the channel owner through the shared kit/payments engine,
// and platform money/balance lives only in botpay (see internal/ports).
package domain

import "time"

// Tier is how the customer got this bot from the platform. Platform revenue
// is only the monthly bot rental (single/bulk) or ads on the free tier.
// There is deliberately no commission on the owner's sales and no escrow.
type Tier string

const (
	TierFree Tier = "free" // ads shown, tight limits
	TierPaid Tier = "paid" // single-bot monthly rental
	TierBulk Tier = "bulk" // inside a bulk multi-bot package
)

// Limits per tier (channels / simultaneously active plans).
func (t Tier) Limits() (channels, plans int) {
	switch t {
	case TierFree:
		return 1, 2
	case TierPaid:
		return 3, 100
	case TierBulk:
		return 10, 100
	}
	return 0, 0
}

// Instance is one customer's seller bot.
type Instance struct {
	ID         string
	OwnerID    int64 // telegram id of the bot owner (channel owner)
	Tier       Tier
	GraceDays  int  // 0..7, default 3
	TrialDays  int  // 0 = trial off
	ShowCount  bool // show subscriber count on the sales card
	AdsEnabled bool // forced on for TierFree by the platform, not owner choice
	CreatedAt  time.Time
}

// Channel is a private channel/group the bot administers.
type Channel struct {
	ID         string
	InstanceID string
	ChatID     int64
	Title      string
	AdminOK    bool // bot is admin with invite+ban rights; sales fail closed when false
	CanInvite  bool
	CanBan     bool
	CreatedAt  time.Time
}

// Healthy reports whether selling/joining may proceed (fail-closed).
func (c Channel) Healthy() bool { return c.AdminOK && c.CanInvite && c.CanBan }

// Plan is one subscription offer for a channel.
type Plan struct {
	ID         string
	InstanceID string
	ChannelID  string
	Name       string
	Days       int
	PriceMinor int64 // minor unit of Currency; paid to the owner via kit/payments
	Currency   string
	Capacity   int // 0 = unlimited
	Active     bool
	Sort       int
}

// Discount is a percent code the owner creates (product data only; the
// discounted amount is what kit/payments is asked to collect).
type Discount struct {
	ID         string
	InstanceID string
	Code       string
	Percent    int // 1..90
	UsesLeft   int // -1 = unlimited
	ExpiresAt  time.Time
}

// OrderStatus: pending -> paid (activated) | expired | refund_needed.
type OrderStatus string

const (
	OrderPending      OrderStatus = "pending"
	OrderPaid         OrderStatus = "paid"
	OrderExpired      OrderStatus = "expired"
	OrderRefundNeeded OrderStatus = "refund_needed" // late payment: kit/payments refund, no activation
)

// Order is a purchase intent. It holds no money; kit/payments collects it
// straight into the owner's configured methods.
type Order struct {
	ID           string
	InstanceID   string
	ChannelID    string
	PlanID       string
	BuyerID      int64
	AmountMinor  int64
	Currency     string
	DiscountCode string
	Status       OrderStatus
	CheckoutRef  string // reference returned by kit/payments
	PaymentRef   string // set when kit/payments reports paid
	Idempotency  string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	PaidAt       *time.Time
}

// SubStatus lifecycle: trial/active -> grace -> removed; expired is the
// moment before grace handling in a sweep.
type SubStatus string

const (
	SubTrial   SubStatus = "trial"
	SubActive  SubStatus = "active"
	SubGrace   SubStatus = "grace"
	SubExpired SubStatus = "expired"
	SubRemoved SubStatus = "removed"
)

// Subscription is one user's access to one channel.
type Subscription struct {
	ID         string
	InstanceID string
	ChannelID  string
	PlanID     string
	UserID     int64
	Status     SubStatus
	StartsAt   time.Time
	ExpiresAt  time.Time
	Joined     bool   // actually inside the channel (chat_member)
	Source     string // "purchase" | "trial" | "manual"
	RemoveWhy  string
	UpdatedAt  time.Time
}

// AccessOK: may the user be (re)admitted right now?
func (s Subscription) AccessOK(now time.Time) bool {
	switch s.Status {
	case SubTrial, SubActive:
		return now.Before(s.ExpiresAt)
	case SubGrace:
		return true // grace end is enforced by the sweep, which removes
	}
	return false
}

// InviteGrant is a one-time, buyer-bound join link. Only the hash of our
// grant token is stored; the raw Telegram link is never logged.
type InviteGrant struct {
	ID             string
	InstanceID     string
	SubscriptionID string
	ChannelID      string
	ChatID         int64
	UserID         int64
	TokenHash      string
	Link           string // telegram invite link (join-request, member_limit=1)
	ExpiresAt      time.Time
	UsedAt         *time.Time
	Revoked        bool
	DeclinedCount  int // strangers who tried this link
}

// Reminder is a deduped due notice (3d / 1d / expiry / grace-end).
type Reminder struct {
	Key        string // instance|sub|kind|expiry-unix -> idempotent
	InstanceID string
	SubID      string
	UserID     int64
	Kind       string
	DueAt      time.Time
	SentAt     *time.Time
}

// Audit entry for manual owner actions.
type Audit struct {
	InstanceID string
	ActorID    int64
	Action     string
	Target     string
	At         time.Time
}
