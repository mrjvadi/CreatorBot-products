// Package pay is the pure domain of selling access: plans, prices, the
// payment state machine and the entitlement a code names. No Telegram, no
// database, no network (UP-07).
package pay

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Currency of a plan. Amounts are integers in its minor unit.
type Currency string

const (
	IRT  Currency = "IRT"  // toman, 0 decimals
	TON  Currency = "TON"  // nanoton, 9 decimals
	TRON Currency = "TRON" // sun, 6 decimals
	XTR  Currency = "XTR"  // Telegram Stars, 0 decimals
)

// Decimals is how many decimal places the major unit has.
func (c Currency) Decimals() int {
	switch c {
	case TON:
		return 9
	case TRON:
		return 6
	}
	return 0
}

// Valid reports whether c is a currency a plan may use.
func (c Currency) Valid() bool {
	switch c {
	case IRT, TON, TRON, XTR:
		return true
	}
	return false
}

// Method of payment.
type Method string

const (
	Zarinpal Method = "zarinpal"
	Zibal    Method = "zibal"
	Card     Method = "card"
	TONWal   Method = "ton"
	TRONWal  Method = "tron"
	Stars    Method = "stars"
	Grant    Method = "grant" // an admin gave the plan by hand; not offered to users
	// Wallet is the balance; a purchase from it keeps no payments row.
	Wallet Method = "wallet"
)

// Offered are the methods a user may choose, in display order.
var Offered = []Method{Zarinpal, Zibal, Card, TONWal, TRONWal, Stars}

// Valid reports whether m is a method a user may choose.
func (m Method) Valid() bool {
	for _, o := range Offered {
		if o == m {
			return true
		}
	}
	return false
}

// Gateway reports whether the money moves through an HTTP gateway the bot
// verifies itself.
// Every kind that is not one of the others is an online gateway.
func (m Method) Gateway() bool {
	switch m {
	case "", Card, TONWal, TRONWal, Stars, Grant, Wallet:
		return false
	}
	return true
}

// Manual reports whether an admin must confirm by hand.
func (m Method) Manual() bool { return m == Card || m == TONWal || m == TRONWal }

// Currency is the only currency a method accepts.
func (m Method) Currency() Currency {
	switch m {
	case TONWal:
		return TON
	case TRONWal:
		return TRON
	case Stars:
		return XTR
	}
	return IRT
}

// Fa is the Persian name shown to users.
func (m Method) Fa() string {
	switch m {
	case Zarinpal:
		return "زرین‌پال"
	case Zibal:
		return "زیبال"
	case Card:
		return "کارت به کارت"
	case TONWal:
		return "TON"
	case TRONWal:
		return "TRON"
	case Stars:
		return "ستاره تلگرام"
	case Grant:
		return "تخصیص دستی"
	}
	return string(m)
}

// LifetimeDays is the DurationDays of a plan that never ends.
const LifetimeDays = 0

// Forever is the expiry stored for a lifetime subscription. A real timestamp
// (not NULL or infinity) so every "expires_at > now" comparison keeps working
// unchanged and a lifetime subscription is simply one that never lapses.
var Forever = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)

// IsForever reports whether an expiry is the lifetime marker.
func IsForever(t time.Time) bool { return !t.Before(Forever) }

// Plan is something a user can buy.
type Plan struct {
	ID         int64
	Title      string
	PriceMinor int64
	Currency   Currency
	// DurationDays is how long a purchase lasts; LifetimeDays (0) means for ever.
	DurationDays int
	Active       bool
	SortOrder    int
}

// ErrInvalid marks input a person can fix; the message is shown to them.
var ErrInvalid = errors.New("invalid")

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Lifetime reports whether buying this plan never expires.
func (p Plan) Lifetime() bool { return p.DurationDays == LifetimeDays }

// Validate checks a plan before it is stored.
func (p Plan) Validate() error {
	t := strings.TrimSpace(p.Title)
	if t == "" || len([]rune(t)) > 60 {
		return invalid("plan title must be 1-60 characters")
	}
	if !p.Currency.Valid() {
		return invalid("unknown currency")
	}
	if p.PriceMinor <= 0 {
		return invalid("price must be greater than zero")
	}
	if p.DurationDays < 0 || p.DurationDays > 3650 {
		return invalid("duration must be 1-3650 days, or 0 for a lifetime plan")
	}
	return nil
}

// ParsePrice turns a decimal string like "1.5" into minor units of c, exactly
// (no floats). Extra decimals beyond the currency's precision are refused.
func ParsePrice(s string, c Currency) (int64, error) {
	s = strings.TrimSpace(strings.ReplaceAll(s, ",", ""))
	if s == "" || !c.Valid() {
		return 0, invalid("price is required")
	}
	whole, frac, _ := strings.Cut(s, ".")
	d := c.Decimals()
	if len(frac) > d || whole == "" && frac == "" {
		return 0, invalid("too many decimals for %s", c)
	}
	for _, r := range whole + frac {
		if r < '0' || r > '9' {
			return 0, invalid("price must be a number")
		}
	}
	frac += strings.Repeat("0", d-len(frac))
	if whole == "" {
		whole = "0"
	}
	if len(whole) > 12 {
		return 0, invalid("price is too large")
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, invalid("price must be a number")
	}
	var f int64
	if d > 0 {
		f, _ = strconv.ParseInt(frac, 10, 64)
	}
	mul := int64(1)
	for i := 0; i < d; i++ {
		mul *= 10
	}
	return w*mul + f, nil
}

// FormatPrice is the inverse of ParsePrice, without trailing zeros.
func FormatPrice(minor int64, c Currency) string {
	d := c.Decimals()
	if d == 0 {
		return strconv.FormatInt(minor, 10)
	}
	mul := int64(1)
	for i := 0; i < d; i++ {
		mul *= 10
	}
	w, f := minor/mul, minor%mul
	if f == 0 {
		return strconv.FormatInt(w, 10)
	}
	fs := strings.TrimRight(fmt.Sprintf("%0*d", d, f), "0")
	return strconv.FormatInt(w, 10) + "." + fs
}

// Status of a payment.
type Status string

const (
	Pending   Status = "pending"
	Confirmed Status = "confirmed"
	Rejected  Status = "rejected"
	Failed    Status = "failed"
	Refunded  Status = "refunded"
)

// CanMove reports whether the state machine allows from -> to. Same-state is
// not a move: callers treat "already confirmed" as an idempotent success.
func CanMove(from, to Status) bool {
	switch from {
	case Pending:
		return to == Confirmed || to == Rejected || to == Failed
	case Confirmed:
		return to == Refunded
	}
	return false
}

// ── entitlement ────────────────────────────────────────────────────────────

// Entitlement is what a code requires: any active subscription, or one plan.
type Entitlement struct {
	Any    bool
	PlanID int64
}

// ParseEntitlement reads codes.entitlement. ok is false for "" (free).
func ParseEntitlement(s string) (e Entitlement, ok bool, err error) {
	switch {
	case s == "":
		return e, false, nil
	case s == "any":
		return Entitlement{Any: true}, true, nil
	case strings.HasPrefix(s, "plan:"):
		id, perr := strconv.ParseInt(strings.TrimPrefix(s, "plan:"), 10, 64)
		if perr != nil || id <= 0 {
			return e, false, invalid("bad entitlement %q", s)
		}
		return Entitlement{PlanID: id}, true, nil
	}
	return e, false, invalid("bad entitlement %q", s)
}

// String is the stored form.
func (e Entitlement) String() string {
	if e.Any {
		return "any"
	}
	return "plan:" + strconv.FormatInt(e.PlanID, 10)
}

// Compatible reports whether a method can pay a plan (same currency).
func Compatible(m Method, p Plan) bool { return m.Valid() && m.Currency() == p.Currency }
