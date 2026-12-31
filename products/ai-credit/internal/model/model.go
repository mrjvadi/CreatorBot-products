// Package model holds the shared domain types of the ai-credit bot:
// credit tiers, plans and per-instance settings.
//
// Money never lives here. A credit is an internal usage unit of this bot
// (one request on one tier), not a wallet balance: real money and balances
// belong to botpay, and any future checkout belongs to kit/payments.
package model

import "time"

// Tier is a credit class. Balances are kept per tier and never convert
// between tiers, because provider costs differ by orders of magnitude.
type Tier string

const (
	TierChatLight Tier = "chat_light" // everyday chat
	TierChatPro   Tier = "chat_pro"   // stronger chat model
	TierImage     Tier = "image"      // one generated image
)

// AllTiers is the stable display order.
var AllTiers = []Tier{TierChatLight, TierChatPro, TierImage}

// Valid reports whether t is a known tier.
func (t Tier) Valid() bool {
	switch t {
	case TierChatLight, TierChatPro, TierImage:
		return true
	}
	return false
}

// TierSpec is the hard ceiling of one request on a tier. The ceilings are
// what make the worst-case provider cost of a credit knowable in advance,
// so a daily cost cap can be enforced before any provider call.
type TierSpec struct {
	Tier              Tier
	MaxInputTokens    int
	MaxOutputTokens   int
	WorstCostMicroUSD int64 // worst-case provider cost of one request
	Enabled           bool  // platform kill switch for this tier
}

// DefaultTierSpecs returns the design-time ceilings. Prices are sample
// figures from the design document, not a live provider quote; the
// platform owner replaces them once a provider is chosen.
func DefaultTierSpecs() map[Tier]TierSpec {
	return map[Tier]TierSpec{
		TierChatLight: {Tier: TierChatLight, MaxInputTokens: 2000, MaxOutputTokens: 800, WorstCostMicroUSD: 780, Enabled: true},
		TierChatPro:   {Tier: TierChatPro, MaxInputTokens: 4000, MaxOutputTokens: 1500, WorstCostMicroUSD: 25000, Enabled: true},
		TierImage:     {Tier: TierImage, MaxInputTokens: 1000, MaxOutputTokens: 0, WorstCostMicroUSD: 40000, Enabled: true},
	}
}

// Plan is how the bot owner rents this bot from the platform. Revenue is
// the monthly rent only (single or bulk); the free plan carries mandatory
// platform ads. There is no per-pack sale, escrow or revenue share in
// this build — see README, "تصمیم لازم از کاربر".
type Plan string

const (
	PlanFree   Plan = "free"   // ads mandatory, light tier only
	PlanSingle Plan = "single" // monthly rent, one bot
	PlanBulk   Plan = "bulk"   // monthly rent inside a bulk resource plan
)

// Settings is everything one rented instance may configure. Every record
// in the system carries InstanceID; settings are stored per instance.
type Settings struct {
	InstanceID string `json:"instance_id"`
	Plan       Plan   `json:"plan"`
	OwnerID    int64  `json:"owner_id"` // telegram id of the bot owner

	// EnabledTiers is the owner's on/off choice per tier. The free plan
	// is additionally restricted to the light tier by the service.
	EnabledTiers map[Tier]bool `json:"enabled_tiers"`

	// MonthlyAllowance is the credit pool included in the monthly rent,
	// per tier. It is granted once per period (idempotent) and the owner
	// decides how it reaches end users (daily quota / manual grants).
	MonthlyAllowance map[Tier]int `json:"monthly_allowance"`

	// DailyFreeQuota is the per-user daily free requests on the light
	// tier, funded from the monthly pool (paid plans) or the platform
	// ads budget (free plan). Zero disables it.
	DailyFreeQuota int `json:"daily_free_quota"`

	// DailyUserCap caps settled+reserved requests per user per day.
	DailyUserCap int `json:"daily_user_cap"`

	// DailyCostCapMicroUSD caps the worst-case provider cost of this
	// instance per day. Zero means no instance cap (platform cap still
	// applies in production).
	DailyCostCapMicroUSD int64 `json:"daily_cost_cap_micro_usd"`

	// WelcomeText is shown on /start when set; empty uses the catalogue.
	WelcomeText string `json:"welcome_text"`

	// Premium enables Telegram premium presentation (custom emoji /
	// button style) when the bot account supports it, with safe fallback.
	Premium bool `json:"premium"`

	// DefaultLang is "fa" or "en" for users who have not chosen yet.
	DefaultLang string `json:"default_lang"`
}

// DefaultSettings returns sensible defaults for a freshly rented bot, so
// it works professionally before the owner touches anything.
func DefaultSettings(instanceID string, plan Plan, ownerID int64) Settings {
	s := Settings{
		InstanceID:   instanceID,
		Plan:         plan,
		OwnerID:      ownerID,
		EnabledTiers: map[Tier]bool{TierChatLight: true, TierChatPro: true, TierImage: true},
		MonthlyAllowance: map[Tier]int{
			TierChatLight: 3000, TierChatPro: 200, TierImage: 60,
		},
		DailyFreeQuota:       5,
		DailyUserCap:         200,
		DailyCostCapMicroUSD: 5_000_000, // 5 USD worst-case per day
		DefaultLang:          "fa",
	}
	if plan == PlanFree {
		// Free bots are an ads surface: light tier only, small quota,
		// tight daily cost ceiling funded by the ads budget.
		s.EnabledTiers = map[Tier]bool{TierChatLight: true}
		s.MonthlyAllowance = map[Tier]int{TierChatLight: 1500}
		s.DailyFreeQuota = 5
		s.DailyCostCapMicroUSD = 500_000 // 0.50 USD per day
	}
	return s
}

// TierAllowed reports whether the tier may be used on this instance:
// owner switch, plus the free-plan restriction. The platform kill
// switch (TierSpec.Enabled) is checked separately by the service.
func (s Settings) TierAllowed(t Tier) bool {
	if !t.Valid() || !s.EnabledTiers[t] {
		return false
	}
	if s.Plan == PlanFree && t != TierChatLight {
		return false
	}
	return true
}

// AdsMandatory reports whether platform ads must run in this bot.
// Free-plan owners cannot opt out, and no opt-out control is shown.
func (s Settings) AdsMandatory() bool { return s.Plan == PlanFree }

// Source says where a credit lot came from.
type Source string

const (
	SourceMonthlyPool Source = "monthly_pool" // included in the rent
	SourceDailyQuota  Source = "daily_quota"  // per-user daily free quota
	SourceOwnerGrant  Source = "owner_grant"  // owner granted from the pool
)

// CreditExpiry is how long a granted credit stays usable.
const CreditExpiry = 90 * 24 * time.Hour
