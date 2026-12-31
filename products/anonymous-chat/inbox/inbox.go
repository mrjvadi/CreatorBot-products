// Package inbox is the anonymous-inbox feature ("صندوق پیام ناشناس") that
// lives inside a host product (channel-post or shop-support). It is NOT a
// standalone random-chat product: there is no matching, no pool, no gender
// or age filter, and no identity-reveal path anywhere in this package.
//
// Anonymity contract (design §7):
//   - The owner only ever sees a random thread code (e.g. #A3F9K2) and an
//     hour-rounded time. Sender name, username and Telegram id never appear
//     in owner views, panel responses, NATS events or logs.
//   - Internally the sender is keyed by an HMAC hash salted per instance;
//     the raw chat id needed to relay a reply is kept in an unexported
//     field and is only ever used as a delivery address, never rendered.
//   - Message text is relayed, not stored. The only exception is a short,
//     encrypted snapshot taken when a report is filed, purged automatically
//     (see Report and Service.PurgeExpired).
//   - Every record and every store query is scoped by instance_id; there is
//     no cross-instance lookup of any kind.
package inbox

import (
	"errors"
	"time"
)

// InstanceID identifies one customer's bot instance. It scopes all data.
type InstanceID string

// Plan is the host bot's subscription state. Revenue is the host bot's
// monthly subscription only; the free plan carries platform ads outside the
// conversation (start screen and send receipt), never inside it.
type Plan string

const (
	PlanFree Plan = "free"
	PlanPaid Plan = "paid"
)

// ThreadState is the lifecycle of one anonymous conversation thread.
type ThreadState string

const (
	ThreadOpen    ThreadState = "open"
	ThreadClosed  ThreadState = "closed"
	ThreadBlocked ThreadState = "blocked"
)

// ReportCategory is the fixed, one-tap report taxonomy (design §7.3).
type ReportCategory string

const (
	ReportAbuse   ReportCategory = "abuse"   // harassment / threat
	ReportSexual  ReportCategory = "sexual"  // unwanted sexual content
	ReportSpam    ReportCategory = "spam"    // spam / advertising
	ReportScam    ReportCategory = "scam"    // fraud
	ReportMinor   ReportCategory = "minor"   // possibly under-age
	ReportDoxxing ReportCategory = "doxxing" // personal data disclosure
	ReportOther   ReportCategory = "other"
)

// Valid reports whether c is a known category.
func (c ReportCategory) Valid() bool {
	switch c {
	case ReportAbuse, ReportSexual, ReportSpam, ReportScam, ReportMinor, ReportDoxxing, ReportOther:
		return true
	}
	return false
}

// Severe categories are escalated to the platform immediately (design §7.3).
func (c ReportCategory) Severe() bool {
	return c == ReportMinor || c == ReportAbuse || c == ReportDoxxing
}

// Role distinguishes the two sides of a thread without naming either.
type Role string

const (
	RoleOwner  Role = "owner"
	RoleSender Role = "sender"
)

// Sentinel errors. ErrUnavailable is deliberately neutral: a blocked sender,
// a closed inbox and an expired link all look the same from outside, so a
// blocked user cannot confirm they were blocked (design §4.1.6).
var (
	ErrUnavailable     = errors.New("inbox: unavailable")
	ErrForbidden       = errors.New("inbox: forbidden")
	ErrNotFound        = errors.New("inbox: not found")
	ErrQuota           = errors.New("inbox: monthly quota reached")
	ErrRateLimited     = errors.New("inbox: rate limited")
	ErrDuplicate       = errors.New("inbox: duplicate message")
	ErrFiltered        = errors.New("inbox: message filtered")
	ErrTooLong         = errors.New("inbox: message too long")
	ErrEmpty           = errors.New("inbox: empty message")
	ErrConfirmRequired = errors.New("inbox: confirmation required")
	ErrBadCallback     = errors.New("inbox: invalid callback")
	ErrNotConfigured   = errors.New("inbox: not configured")
)

// FilterReason says why a message was rejected, for a helpful user message.
// It never echoes the offending content back.
type FilterReason string

const (
	FilterLink     FilterReason = "link"
	FilterUsername FilterReason = "username"
	FilterPhone    FilterReason = "phone"
	FilterEmail    FilterReason = "email"
	FilterWord     FilterReason = "word"
)

// FilterError wraps ErrFiltered with a reason.
type FilterError struct{ Reason FilterReason }

func (e *FilterError) Error() string { return ErrFiltered.Error() + ": " + string(e.Reason) }
func (e *FilterError) Unwrap() error { return ErrFiltered }

// Settings is one instance's inbox configuration. Grouped the same way in
// the bot and the web panel (UX standard §11): general, texts, conversation,
// filters, plan.
type Settings struct {
	InstanceID InstanceID
	OwnerID    int64 // host bot owner's Telegram id; internal, never shown to senders

	// General
	Enabled bool
	Plan    Plan

	// Texts (owner-editable; empty means the built-in fa/en default)
	Welcome   map[string]string // lang -> text
	AutoReply map[string]string // lang -> text; empty map disables it

	// Conversation
	AllowFollowUp bool // sender may continue the thread after the first message

	// Filters
	BlockedWords []string // owner's extra words, on top of the platform list

	// Plan / quota
	MonthlyQuota   int // 0 = unlimited (paid); free default is DefaultFreeQuota
	UsedThisPeriod int
	PeriodStart    time.Time

	// Personal link. Only the hash is stored; the token itself is shown to
	// the owner once at rotation time.
	LinkHash      string
	LinkExpiresAt time.Time
}

// DefaultFreeQuota is the free plan's monthly received-message cap (§2).
const DefaultFreeQuota = 50

// AdsEnabled reports whether platform ads/branding may be shown in the
// non-conversation spots (start screen, send receipt). Paid: never.
func (s *Settings) AdsEnabled() bool { return s.Plan != PlanPaid }

// Thread is one anonymous conversation. Exported fields are safe to show the
// owner; unexported fields are relay-only and never rendered or logged.
type Thread struct {
	InstanceID InstanceID
	Code       string // random, meaningless, e.g. "A3F9K2"
	State      ThreadState
	CreatedAt  time.Time
	LastAt     time.Time
	SenderMsgs int
	OwnerMsgs  int

	senderHash   string // HMAC(instance salt, sender id): block/rate-limit key
	senderChatID int64  // relay address only; never exposed
	ring         []ringMsg
}

// ringMsg is a bounded in-memory tail kept solely so a report can snapshot
// recent context. It is never persisted by the memory store beyond process
// life and never shown in the panel except via an audited report snapshot.
type ringMsg struct {
	From Role
	Text string
	At   time.Time
}

// OwnerView is everything the owner may see about a thread: code, rounded
// time, counts, state. No identity, no message text.
type OwnerView struct {
	Code        string      `json:"code"`
	State       ThreadState `json:"state"`
	CreatedHour time.Time   `json:"created_hour"` // rounded to the hour (§7.1)
	LastHour    time.Time   `json:"last_hour"`
	SenderMsgs  int         `json:"sender_msgs"`
	OwnerMsgs   int         `json:"owner_msgs"`
}

func (t *Thread) view() OwnerView {
	return OwnerView{
		Code: t.Code, State: t.State,
		CreatedHour: t.CreatedAt.Truncate(time.Hour),
		LastHour:    t.LastAt.Truncate(time.Hour),
		SenderMsgs:  t.SenderMsgs, OwnerMsgs: t.OwnerMsgs,
	}
}

// Delivery is an instruction for the host bot to send one fresh message
// (never a forward, never a copy — design §7.2). ToChatID is a relay
// address for the host only; it must not be rendered to the other party.
type Delivery struct {
	ToChatID int64
	Code     string // thread code to display (owner side) or reference
	Text     string
	FromRole Role
}

// Block records a one-directional block inside one instance.
type Block struct {
	InstanceID InstanceID
	Code       string // thread the block came from (display only)
	By         Role
	At         time.Time

	senderHash string // who is blocked when By==owner; whose inbox when By==sender
}

// BlockView is the panel-safe form of a Block: code and time only.
type BlockView struct {
	Code string    `json:"code"`
	By   Role      `json:"by"`
	At   time.Time `json:"at"`
}

// Report is a filed report. The snapshot (if any) is AES-GCM encrypted with
// the service snapshot key and expires automatically.
type Report struct {
	ID         string
	InstanceID InstanceID
	Code       string
	By         Role
	Category   ReportCategory
	Severe     bool
	Status     string // "open", "dismissed", "warned", "banned"
	CreatedAt  time.Time
	ExpiresAt  time.Time // snapshot purge deadline

	snapshotEnc []byte // encrypted JSON of recent ring messages; may be nil
	senderHash  string // for ban decisions; never rendered
}

// ReportView is the panel-safe form of a Report (no identity, no text).
type ReportView struct {
	ID        string         `json:"id"`
	Code      string         `json:"code"`
	By        Role           `json:"by"`
	Category  ReportCategory `json:"category"`
	Severe    bool           `json:"severe"`
	Status    string         `json:"status"`
	CreatedAt time.Time      `json:"created_at"`
}

func (r *Report) view() ReportView {
	return ReportView{ID: r.ID, Code: r.Code, By: r.By, Category: r.Category,
		Severe: r.Severe, Status: r.Status, CreatedAt: r.CreatedAt}
}

// Stats is the aggregate-only panel dashboard data (§8). No content, no ids.
type Stats struct {
	Enabled        bool      `json:"enabled"`
	Plan           Plan      `json:"plan"`
	ReceivedPeriod int       `json:"received_period"`
	MonthlyQuota   int       `json:"monthly_quota"` // 0 = unlimited
	OpenThreads    int       `json:"open_threads"`
	Blocked        int       `json:"blocked"`
	OpenReports    int       `json:"open_reports"`
	LinkExpiresAt  time.Time `json:"link_expires_at,omitempty"`
}
