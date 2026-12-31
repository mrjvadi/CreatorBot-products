// Package domain holds the digital-shop core types and the order state
// machine. It has no I/O: every rule here is unit-testable in isolation.
//
// Money rule (platform law, overrides the design doc's margin/escrow model):
// the platform never intermediates buyer money. The buyer pays the shop
// owner directly through the owner's own kit/payments methods; platform
// income is only the monthly bot subscription (single/bulk) or ads on the
// free plan. There is no escrow, deposit, settlement or sales commission
// anywhere in this package.
package domain

import (
	"errors"
	"fmt"
	"time"
)

// Category is a product family on the shelf.
type Category string

const (
	CatStars   Category = "stars"   // Telegram Stars packs, delivered to a username
	CatPremium Category = "premium" // Telegram Premium durations, delivered to a username
	CatNumber  Category = "number"  // virtual number session (reserve -> SMS code)
	CatGift    Category = "gift"    // gift card / game code, delivered as a code
)

// DeliveryKind says how a fulfilled order reaches the buyer.
type DeliveryKind string

const (
	DeliverToUsername DeliveryKind = "username" // supplier credits the recipient account
	DeliverCode       DeliveryKind = "code"     // a redeemable code is shown once
	DeliverNumber     DeliveryKind = "number"   // a phone number + incoming SMS code
)

// SKU is one sellable item in the base catalog. Prices are placeholders and
// MUST be re-tested against a real supplier before any real sale
// (نیازمند تست واقعی); no supplier is chosen or connected in this build.
type SKU struct {
	ID         string
	Category   Category
	TitleFA    string
	TitleEN    string
	Amount     int64 // stars count / premium months / 1 for number & gift
	Delivery   DeliveryKind
	BasePrice  Money // suggested price; owner may override per instance
	NeedsPrice bool  // true: price is a placeholder, نیازمند تست واقعی
}

// Money is an amount in minor units. Currency is "TON" (nanoTON) for
// settlement; display conversion (toman for fa, USD for en) is presentation
// only and never changes the settled amount.
type Money struct {
	Minor    int64
	Currency string
}

func TON(nano int64) Money { return Money{Minor: nano, Currency: "TON"} }

// Listing is one instance's shelf entry for a SKU: the shop owner's price
// and on/off switch. Scoped by InstanceID like every other record.
type Listing struct {
	InstanceID string
	SKUID      string
	Price      Money
	Enabled    bool
	Sort       int
	// PriceVerified is set only after the owner confirms a real price
	// against a real supplier. Placeholder seed prices are never
	// sellable: Enabled alone is not enough (price guard).
	PriceVerified bool
}

// Plan is the platform subscription state of an instance. It only gates
// caps and ads; it never touches buyer money.
type Plan string

const (
	PlanFree Plan = "free" // mandatory platform ads (never labelled as such to users), lower caps
	PlanPaid Plan = "paid" // single or bulk subscription; ads only owner-approved
)

// Instance is one customer's shop bot.
type Instance struct {
	ID        string
	OwnerID   int64 // Telegram user id of the shop owner
	Plan      Plan
	ShopName  string
	CreatedAt time.Time
}

// OrderState is the order state machine. Transitions are compare-and-set in
// the store; final states never move again.
type OrderState string

const (
	StateQuoted           OrderState = "quoted"
	StateAwaitingPayment  OrderState = "awaiting_payment"
	StatePaid             OrderState = "paid" // payment confirmed by kit/payments
	StatePlacing          OrderState = "placing"
	StateDelivered        OrderState = "delivered"
	StateFailedRefunded   OrderState = "failed_refunded"
	StateUncertain        OrderState = "uncertain" // supplier timeout after send
	StateManualReview     OrderState = "manual_review"
	StateCancelledExpired OrderState = "cancelled_expired"
)

func (s OrderState) Final() bool {
	switch s {
	case StateDelivered, StateFailedRefunded, StateCancelledExpired:
		return true
	}
	return false
}

// allowed transitions; anything else is a bug or a forged callback.
var transitions = map[OrderState][]OrderState{
	StateQuoted:          {StateAwaitingPayment, StateCancelledExpired},
	StateAwaitingPayment: {StatePaid, StateCancelledExpired},
	StatePaid:            {StatePlacing, StateFailedRefunded, StateManualReview},
	StatePlacing:         {StateDelivered, StateFailedRefunded, StateUncertain, StateManualReview},
	StateUncertain:       {StateDelivered, StateFailedRefunded, StateManualReview},
	StateManualReview:    {StateDelivered, StateFailedRefunded},
}

func CanTransition(from, to OrderState) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// Quote locks the buyer price for a short window so supplier/FX movement
// never raises the price after payment.
type Quote struct {
	ID         string
	InstanceID string
	SKUID      string
	BuyerID    int64
	Recipient  string // username for stars/premium; "" otherwise
	Price      Money
	ExpiresAt  time.Time
}

func (q Quote) Expired(now time.Time) bool { return now.After(q.ExpiresAt) }

// Order is one purchase. IdempotencyKey is unique per instance; the supplier
// is always called with ClientRef == ID so a retry can never double-deliver.
type Order struct {
	ID             string
	InstanceID     string
	SKUID          string
	Category       Category
	BuyerID        int64
	Recipient      string
	Price          Money
	State          OrderState
	IdempotencyKey string
	PaymentRef     string // kit/payments reference, set when payment opens
	// DeliverySecret is the gift code / SMS code. It is shown to the buyer
	// exactly once in a new message, masked everywhere else, and never
	// written to logs (see internal/mask).
	DeliverySecret string
	DeliveryNote   string // e.g. reserved number (masked in panel/logs)
	FailReason     string // categorised key, never a supplier name
	CreatedAt      time.Time
	UpdatedAt      time.Time
	DeliveredAt    time.Time
}

// Settings are the owner's grouped shop settings. One model for bot and
// web panel (same groups, same names, same defaults).
type Settings struct {
	InstanceID string
	// Group: appearance & texts
	WelcomeFA string
	WelcomeEN string
	// Group: sales limits (0 = plan default)
	MaxOrderTON   int64 // nanoTON cap per order
	DailyOrderCap int   // orders per day for the whole shop
	BuyerDailyCap int   // orders per buyer per day
	// Group: delivery
	SupportUsername string
}

func DefaultSettings(instanceID string) Settings {
	return Settings{
		InstanceID: instanceID,
		WelcomeFA:  "به فروشگاه دیجیتال خوش آمدید. کالای موردنظرتان را انتخاب کنید؛ تحویل بلافاصله بعد از پرداخت انجام می‌شود.",
		WelcomeEN:  "Welcome to the digital shop. Pick a product; delivery happens right after payment.",
	}
}

// Caps returns effective limits for a plan, applying owner settings where
// they are stricter. Free plan caps are hard ceilings.
func Caps(plan Plan, s Settings) (maxOrderNano int64, daily, buyerDaily int) {
	maxOrderNano, daily, buyerDaily = 50_000_000_000, 200, 20 // paid defaults: 50 TON
	if plan == PlanFree {
		maxOrderNano, daily, buyerDaily = 5_000_000_000, 30, 5 // free: 5 TON
	}
	if s.MaxOrderTON > 0 && s.MaxOrderTON < maxOrderNano {
		maxOrderNano = s.MaxOrderTON
	}
	if s.DailyOrderCap > 0 && s.DailyOrderCap < daily {
		daily = s.DailyOrderCap
	}
	if s.BuyerDailyCap > 0 && s.BuyerDailyCap < buyerDaily {
		buyerDaily = s.BuyerDailyCap
	}
	return
}

var (
	ErrNotFound       = errors.New("not found")
	ErrCrossInstance  = errors.New("record belongs to another instance")
	ErrQuoteExpired   = errors.New("quote expired")
	ErrCapExceeded    = errors.New("limit exceeded")
	ErrInvalidState   = errors.New("invalid order state")
	ErrRecipient      = errors.New("invalid recipient")
	ErrSKUUnavailable = errors.New("sku unavailable")
)

// BaseCatalog is the default shelf. ALL prices are placeholders marked
// نیازمند تست واقعی (NeedsPrice): no supplier is selected, no real price
// has been verified, and nothing here may be sold at these numbers.
func BaseCatalog() []SKU {
	ph := func(ton float64) Money { return TON(int64(ton * 1e9)) }
	return []SKU{
		{ID: "stars-50", Category: CatStars, TitleFA: "50 استارز", TitleEN: "50 Stars", Amount: 50, Delivery: DeliverToUsername, BasePrice: ph(0.9), NeedsPrice: true},
		{ID: "stars-100", Category: CatStars, TitleFA: "100 استارز", TitleEN: "100 Stars", Amount: 100, Delivery: DeliverToUsername, BasePrice: ph(1.8), NeedsPrice: true},
		{ID: "stars-250", Category: CatStars, TitleFA: "250 استارز", TitleEN: "250 Stars", Amount: 250, Delivery: DeliverToUsername, BasePrice: ph(4.5), NeedsPrice: true},
		{ID: "stars-500", Category: CatStars, TitleFA: "500 استارز", TitleEN: "500 Stars", Amount: 500, Delivery: DeliverToUsername, BasePrice: ph(9), NeedsPrice: true},
		{ID: "premium-3m", Category: CatPremium, TitleFA: "پریمیوم 3 ماهه", TitleEN: "Premium 3 months", Amount: 3, Delivery: DeliverToUsername, BasePrice: ph(4), NeedsPrice: true},
		{ID: "premium-6m", Category: CatPremium, TitleFA: "پریمیوم 6 ماهه", TitleEN: "Premium 6 months", Amount: 6, Delivery: DeliverToUsername, BasePrice: ph(7.5), NeedsPrice: true},
		{ID: "premium-12m", Category: CatPremium, TitleFA: "پریمیوم 12 ماهه", TitleEN: "Premium 12 months", Amount: 12, Delivery: DeliverToUsername, BasePrice: ph(14), NeedsPrice: true},
		{ID: "number-1", Category: CatNumber, TitleFA: "شماره مجازی (یک‌بار مصرف)", TitleEN: "Virtual number (one-time)", Amount: 1, Delivery: DeliverNumber, BasePrice: ph(0.5), NeedsPrice: true},
		{ID: "gift-10", Category: CatGift, TitleFA: "گیفت‌کارت 10 دلاری", TitleEN: "Gift card $10", Amount: 10, Delivery: DeliverCode, BasePrice: ph(3.2), NeedsPrice: true},
		{ID: "gift-25", Category: CatGift, TitleFA: "گیفت‌کارت 25 دلاری", TitleEN: "Gift card $25", Amount: 25, Delivery: DeliverCode, BasePrice: ph(8), NeedsPrice: true},
	}
}

// DefaultListings seeds a new instance with the catalog OFF and prices
// unverified. Nothing is sellable until a real supplier exists and the
// owner confirms a real price per SKU (PriceVerified) and enables it.
func DefaultListings(instanceID string) []Listing {
	var out []Listing
	for i, sku := range BaseCatalog() {
		out = append(out, Listing{
			InstanceID: instanceID, SKUID: sku.ID, Price: sku.BasePrice,
			Enabled: false, PriceVerified: false, Sort: i,
		})
	}
	return out
}

func SKUByID(id string) (SKU, bool) {
	for _, s := range BaseCatalog() {
		if s.ID == id {
			return s, true
		}
	}
	return SKU{}, false
}

// ValidateRecipient checks a Telegram username shape. Existence is confirmed
// by the supplier at placement; a bad recipient fails closed with refund.
func ValidateRecipient(u string) error {
	if len(u) < 5 || len(u) > 33 || u[0] != '@' {
		return fmt.Errorf("%w: %s", ErrRecipient, "username must look like @name")
	}
	for _, r := range u[1:] {
		ok := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
		if !ok {
			return fmt.Errorf("%w: bad character", ErrRecipient)
		}
	}
	return nil
}
