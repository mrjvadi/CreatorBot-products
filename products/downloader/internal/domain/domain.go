// Package domain holds the shared types of the downloader product.
//
// Money rule (platform law): this product never holds a balance. Prices are
// only *quoted* here (in milli-TON); every charge goes through the shared
// kit/payments interface backed by botpay (see internal/payments). There is
// no escrow, deposit, settlement or commission logic in this product: the
// only revenue is the monthly bot subscription (single/bulk, sold by the
// platform) plus ads on the free bot, and the end-user Pro/VIP subscription
// sold inside the bot through the same shared payment module.
package domain

import "time"

// Tier is the end-user subscription level inside one bot instance.
type Tier string

const (
	TierFree Tier = "free"
	TierPro  Tier = "pro"
	TierVIP  Tier = "vip"
)

// TierLimits are the fair-use caps of a tier. Quota is counted in half
// units: a fresh resolve costs 2, a cache hit costs 1, so "3 downloads a
// day, cached ones count half" is exact integer arithmetic.
type TierLimits struct {
	DailyUnits  int // half-units per day
	Concurrency int // simultaneous jobs
	Priority    int // queue lane: higher runs first
}

func Limits(t Tier) TierLimits {
	switch t {
	case TierVIP:
		return TierLimits{DailyUnits: 600, Concurrency: 3, Priority: 2} // 300/day
	case TierPro:
		return TierLimits{DailyUnits: 100, Concurrency: 2, Priority: 1} // 50/day
	default:
		return TierLimits{DailyUnits: 6, Concurrency: 1, Priority: 0} // 3/day
	}
}

// InstancePlan is the plan the bot owner bought from the platform
// (monthly, single-bot or from a bulk quota). It caps unique resolves per
// day for the whole bot: that cap is what bounds resolver cost.
type InstancePlan string

const (
	PlanFree     InstancePlan = "free"
	PlanPro      InstancePlan = "pro"
	PlanBusiness InstancePlan = "business"
)

// DailyResolveCap is the unique-resolve ceiling of the plan.
func (p InstancePlan) DailyResolveCap() int {
	switch p {
	case PlanBusiness:
		return 6000
	case PlanPro:
		return 2000
	default:
		return 300
	}
}

// AdsMandatory: a free bot carries platform ads and the owner cannot turn
// them off. Paid bots may opt in per ad (handled by the ads service).
func (p InstancePlan) AdsMandatory() bool { return p == PlanFree }

// MediaKind is the delivered file type. Anything else is rejected.
type MediaKind string

const (
	MediaVideo MediaKind = "video"
	MediaPhoto MediaKind = "photo"
)

// Media is one resolved item. CDNURL is only ever produced by the central
// resolver service, never fetched from a user-supplied URL (SSRF guard).
type Media struct {
	Source    string // e.g. "instagram"
	Shortcode string
	Kind      MediaKind
	CDNURL    string
	Owner     string // content owner handle, shown in the caption
	Caption   string
	SizeBytes int64
	Width     int
	Height    int
	DurationS int
}

// Key is the global (layer-1) cache / dedupe key.
func (m Media) Key() string { return m.Source + ":" + m.Shortcode }

// Subscription is an access right only — never money.
type Subscription struct {
	InstanceID string
	UserID     int64
	Tier       Tier
	ExpiresAt  time.Time
}

// Active reports whether the subscription grants its tier at time now.
func (s Subscription) Active(now time.Time) bool {
	return s.Tier != TierFree && now.Before(s.ExpiresAt)
}

// PlanPrice is the owner-configurable monthly price of a user tier,
// quoted in milli-TON (1000 = 1 TON). Display conversion (toman/dollar by
// language) happens at render time; settlement is always TON via botpay.
type PlanPrice struct {
	Tier         Tier
	MonthlyMilli int64
}

// DefaultPrices are the design's suggested defaults.
func DefaultPrices() []PlanPrice {
	return []PlanPrice{
		{Tier: TierPro, MonthlyMilli: 500},
		{Tier: TierVIP, MonthlyMilli: 1000},
	}
}

// JobStatus is the lifecycle of one download job.
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobDone      JobStatus = "done"
	JobFailed    JobStatus = "failed"
	JobCacheHit  JobStatus = "cache_hit"
	JobDuplicate JobStatus = "duplicate" // joined an in-flight job
)
