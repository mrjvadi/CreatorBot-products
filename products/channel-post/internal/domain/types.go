// Package domain holds the product's core types. Every record carries
// InstanceID: one customer bot = one instance, and no query may cross it.
package domain

import "time"

// Plan is the subscription tier sold by the platform console (monthly,
// single or bulk). This product never sells anything itself; it only reads
// the plan and enforces its limits.
type Plan string

const (
	PlanFree     Plan = "free"
	PlanPro      Plan = "pro"
	PlanBusiness Plan = "business"
)

// Limits are the per-plan caps from the design (§2). A zero value means
// "not allowed"; -1 means fair-use unlimited with an abuse ceiling applied
// separately by the service.
type Limits struct {
	Channels        int
	ScheduledActive int
	Recurrences     int
	Templates       int
	ButtonsPerPost  int // free plan keeps room for the platform ad button
	AutoDeleteDays  int
	Admins          int
	StatsDays       int
}

// LimitsFor returns the caps for a plan. Unknown plans fail closed to free.
func LimitsFor(p Plan) Limits {
	switch p {
	case PlanPro:
		return Limits{Channels: 5, ScheduledActive: 200, Recurrences: 10, Templates: 50, ButtonsPerPost: 100, AutoDeleteDays: 90, Admins: 3, StatsDays: 90}
	case PlanBusiness:
		return Limits{Channels: 25, ScheduledActive: 5000, Recurrences: 100, Templates: 500, ButtonsPerPost: 100, AutoDeleteDays: 365, Admins: 15, StatsDays: 365}
	default: // free, and anything unrecognised
		return Limits{Channels: 1, ScheduledActive: 10, Recurrences: 0, Templates: 3, ButtonsPerPost: 2, AutoDeleteDays: 7, Admins: 1, StatsDays: 7}
	}
}

// ChannelKind distinguishes a broadcast channel from a group we post into.
// Group moderation is a different product; here we only post.
type ChannelKind string

const (
	KindChannel ChannelKind = "channel"
	KindGroup   ChannelKind = "group"
)

// ChannelState is the health of the bot's admin rights in a chat.
type ChannelState string

const (
	ChannelOK   ChannelState = "ok"
	ChannelLost ChannelState = "lost" // bot removed / demoted
)

// Channel is one connected destination chat.
type Channel struct {
	ID          string       `json:"id"`
	InstanceID  string       `json:"instance_id"`
	ChatID      int64        `json:"chat_id"`
	Title       string       `json:"title"`
	Username    string       `json:"username,omitempty"`
	Kind        ChannelKind  `json:"kind"`
	State       ChannelState `json:"state"`
	CanPost     bool         `json:"can_post"`
	CanDelete   bool         `json:"can_delete"`
	Timezone    string       `json:"timezone"`
	Signature   string       `json:"signature,omitempty"`
	AdsOptIn    bool         `json:"ads_opt_in"` // paid plans only; meaningless on free
	MemberCount int          `json:"member_count,omitempty"`
	AddedBy     int64        `json:"added_by"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
}

// ButtonKind is what an inline button under a post does.
type ButtonKind string

const (
	ButtonURL      ButtonKind = "url"
	ButtonCallback ButtonKind = "callback" // counter / reaction, counted by us
	ButtonShare    ButtonKind = "share"
	ButtonCopy     ButtonKind = "copy"
	ButtonAd       ButtonKind = "ad" // platform ad button (free: mandatory)
)

// Button is one inline button. CustomEmojiID is a Telegram premium emoji;
// it is only sent when the bot is premium-capable, with a plain fallback.
type Button struct {
	Text          string     `json:"text"`
	Kind          ButtonKind `json:"kind"`
	URL           string     `json:"url,omitempty"`
	Key           string     `json:"key,omitempty"` // callback counter key
	CustomEmojiID string     `json:"custom_emoji_id,omitempty"`
}

// MediaItem is one photo/video/file of a post, referenced by the bot's own
// file_id (never shared between instances).
type MediaItem struct {
	Kind   string `json:"kind"` // photo|video|document|animation
	FileID string `json:"file_id"`
}

// Content is an immutable post body. Editing creates a new Content so stats
// and templates never change under a published post.
type Content struct {
	ID             string      `json:"id"`
	InstanceID     string      `json:"instance_id"`
	Text           string      `json:"text"`
	Media          []MediaItem `json:"media,omitempty"`
	Buttons        [][]Button  `json:"buttons,omitempty"` // rows
	ProtectContent bool        `json:"protect_content"`
	Silent         bool        `json:"silent"`
	CreatedBy      int64       `json:"created_by"`
	CreatedAt      time.Time   `json:"created_at"`
}

// Template is a saved content the owner can post again, with {date},
// {channel} and manually supplied variables substituted at send time.
type Template struct {
	ID         string    `json:"id"`
	InstanceID string    `json:"instance_id"`
	Name       string    `json:"name"`
	ContentID  string    `json:"content_id"`
	CreatedBy  int64     `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// PublicationState is the lifecycle of one publish request.
type PublicationState string

const (
	PubDraft     PublicationState = "draft"
	PubQueued    PublicationState = "queued"
	PubSending   PublicationState = "sending"
	PubDone      PublicationState = "done"
	PubPartial   PublicationState = "partial"
	PubFailed    PublicationState = "failed"
	PubCancelled PublicationState = "cancelled"
	PubMissed    PublicationState = "missed" // scheduled time passed while offline
)

// Publication is one request to post a content to several channels.
type Publication struct {
	ID             string           `json:"id"`
	InstanceID     string           `json:"instance_id"`
	ContentID      string           `json:"content_id"`
	TemplateID     string           `json:"template_id,omitempty"`
	Source         string           `json:"source"` // manual|scheduled|recurring|inbox
	State          PublicationState `json:"state"`
	ScheduledAt    *time.Time       `json:"scheduled_at,omitempty"`
	DeleteAfterSec int64            `json:"delete_after_sec,omitempty"`
	IdempotencyKey string           `json:"idempotency_key"`
	CreatedBy      int64            `json:"created_by"`
	CreatedAt      time.Time        `json:"created_at"`
}

// DeliveryState is the per-destination outcome. Unknown means Telegram may
// or may not have accepted it; it is never blindly retried (no duplicates).
type DeliveryState string

const (
	DeliveryPending DeliveryState = "pending"
	DeliveryClaimed DeliveryState = "claimed"
	DeliverySent    DeliveryState = "sent"
	DeliveryFailed  DeliveryState = "failed"
	DeliveryUnknown DeliveryState = "unknown"
	DeliveryDeleted DeliveryState = "deleted"
)

// Delivery is the post's fate in one channel.
type Delivery struct {
	ID            string        `json:"id"`
	InstanceID    string        `json:"instance_id"`
	PublicationID string        `json:"publication_id"`
	ChannelID     string        `json:"channel_id"`
	State         DeliveryState `json:"state"`
	MessageIDs    []int64       `json:"message_ids,omitempty"`
	Attempts      int           `json:"attempts"`
	LastErrorKind string        `json:"last_error_kind,omitempty"` // not_admin|rate_limited|permanent|unknown
	RetryAfter    *time.Time    `json:"retry_after,omitempty"`
	ClaimedAt     *time.Time    `json:"claimed_at,omitempty"`
	SentAt        *time.Time    `json:"sent_at,omitempty"`
	DeleteAt      *time.Time    `json:"delete_at,omitempty"`
	DeletedAt     *time.Time    `json:"deleted_at,omitempty"`
}

// RecurrenceRule is a repeating schedule in the owner's timezone.
type RecurrenceRule struct {
	Freq     string     `json:"freq"`                // daily|weekly|monthly
	Weekdays []int      `json:"weekdays,omitempty"`  // 0=Sunday, weekly only
	MonthDay int        `json:"month_day,omitempty"` // monthly only, 1..28
	Times    []string   `json:"times"`               // "15:04" local wall times
	Timezone string     `json:"timezone"`
	StartAt  time.Time  `json:"start_at"`
	EndAt    *time.Time `json:"end_at,omitempty"`
	MaxRuns  int        `json:"max_runs,omitempty"`
}

// Recurrence re-posts a template on a rule. Each run is a fresh publication.
type Recurrence struct {
	ID             string         `json:"id"`
	InstanceID     string         `json:"instance_id"`
	TemplateID     string         `json:"template_id"`
	ChannelIDs     []string       `json:"channel_ids"`
	Rule           RecurrenceRule `json:"rule"`
	DeleteAfterSec int64          `json:"delete_after_sec,omitempty"`
	NextRunAt      time.Time      `json:"next_run_at"`
	LastRunAt      *time.Time     `json:"last_run_at,omitempty"`
	RunsDone       int            `json:"runs_done"`
	State          string         `json:"state"` // active|paused|done
	CreatedBy      int64          `json:"created_by"`
	CreatedAt      time.Time      `json:"created_at"`
}

// Perm is one admin permission. Each callback/endpoint checks its own perm,
// never just "is admin".
type Perm string

const (
	PermCompose   Perm = "compose"
	PermSend      Perm = "send"
	PermSchedule  Perm = "schedule"
	PermTemplates Perm = "templates"
	PermChannels  Perm = "channels"
	PermAds       Perm = "ads"
	PermInbox     Perm = "inbox"
	PermSettings  Perm = "settings"
	PermAdmins    Perm = "admins"
	PermStats     Perm = "stats"
)

// AllPerms lists every permission (the owner implicitly has all).
func AllPerms() []Perm {
	return []Perm{PermCompose, PermSend, PermSchedule, PermTemplates, PermChannels, PermAds, PermInbox, PermSettings, PermAdmins, PermStats}
}

// Admin is a person allowed to operate this instance's bot.
type Admin struct {
	InstanceID string        `json:"instance_id"`
	TelegramID int64         `json:"telegram_id"`
	IsOwner    bool          `json:"is_owner"`
	Perms      map[Perm]bool `json:"perms"`
	Lang       string        `json:"lang"` // fa|en
	CreatedAt  time.Time     `json:"created_at"`
}

// Has reports whether the admin may do perm. The owner may do everything.
func (a Admin) Has(p Perm) bool { return a.IsOwner || a.Perms[p] }

// AdPlacement is a platform ad campaign proposed for one channel. Paid
// owners approve/reject; free bots get ads with no opt-out and no label.
// Money (escrow/settlement/revenue share) is NOT handled here by product
// rule: income is the subscription only. See README "decisions needed".
type AdPlacement struct {
	ID         string     `json:"id"`
	InstanceID string     `json:"instance_id"`
	CampaignID string     `json:"campaign_id"`
	ChannelID  string     `json:"channel_id"`
	Kind       string     `json:"kind"` // button|banner
	ButtonText string     `json:"button_text"`
	ButtonURL  string     `json:"button_url"`
	State      string     `json:"state"` // proposed|approved|rejected|running|done
	DecidedBy  int64      `json:"decided_by,omitempty"`
	DecidedAt  *time.Time `json:"decided_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// InboxMessage is one anonymous message to the channel owner. The sender is
// stored only as a salted hash (for blocking / abuse limits) and is never
// shown to the owner or anyone else.
type InboxMessage struct {
	ID         string      `json:"id"`
	InstanceID string      `json:"instance_id"`
	SenderHash string      `json:"-"` // never serialised to panel/bot
	Text       string      `json:"text"`
	Media      []MediaItem `json:"media,omitempty"`
	State      string      `json:"state"` // new|read|replied|published|blocked|deleted
	ReplyText  string      `json:"reply_text,omitempty"`
	CreatedAt  time.Time   `json:"created_at"`
	RepliedAt  *time.Time  `json:"replied_at,omitempty"`
}

// Settings are the instance's grouped, owner-editable options.
type Settings struct {
	InstanceID   string    `json:"instance_id"`
	Lang         string    `json:"lang"` // default fa|en
	Timezone     string    `json:"timezone"`
	Signature    string    `json:"signature,omitempty"`
	InboxEnabled bool      `json:"inbox_enabled"`
	InboxCode    string    `json:"inbox_code"` // rotating public link code
	InboxWelcome string    `json:"inbox_welcome,omitempty"`
	MissedPolicy string    `json:"missed_policy"` // send_late_6h|always|never
	PremiumEmoji bool      `json:"premium_emoji"` // detected capability, not assumed
	UpdatedAt    time.Time `json:"updated_at"`
}

// Click is one callback-button press, kept for stats and anti-fraud dedupe.
type Click struct {
	InstanceID string    `json:"instance_id"`
	DeliveryID string    `json:"delivery_id"`
	ButtonKey  string    `json:"button_key"`
	TelegramID int64     `json:"telegram_id"`
	At         time.Time `json:"at"`
}

// AuditEntry records who did a sensitive action.
type AuditEntry struct {
	InstanceID string    `json:"instance_id"`
	Actor      int64     `json:"actor"`
	Action     string    `json:"action"`
	Target     string    `json:"target"`
	At         time.Time `json:"at"`
}
