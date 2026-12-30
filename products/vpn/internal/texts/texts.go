// Package texts holds the small formatters behind the bot's words (money,
// volume, days left) and what only admins read. Customers' words are in
// package botcopy. Pure: time is always a parameter. Every
// function returns HTML for Telegram with user-controlled values escaped.
package texts

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/botkit/fa"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const gib = 1 << 30

// Unit is the currency's name as customers say it.
func Unit(ctx context.Context, currency string) string {
	switch currency {
	case "IRT":
		return lang.T(ctx, "unit.irt")
	case "IRR":
		return lang.T(ctx, "unit.irr")
	case "XTR":
		return lang.T(ctx, "unit.xtr")
	case "USDT", "USD":
		return lang.T(ctx, "unit.usd")
	}
	return currency
}

// Money is an amount with its unit, in the digits of the language of ctx.
func Money(ctx context.Context, minor int64, currency string) string {
	return lang.T(ctx, "value.money", kitlang.V{"amount": lang.Printer(ctx).Int(minor), "unit": Unit(ctx, currency)})
}

// Volume is how much a service may use; 0 means unlimited.
func Volume(ctx context.Context, b int64) string {
	if b <= 0 {
		return lang.T(ctx, "value.unlimited")
	}
	return size(ctx, b)
}

// size is an amount of data in the unit that reads best; 0 is nothing.
func size(ctx context.Context, b int64) string {
	if b >= gib {
		return Gigabytes(ctx, lang.Printer(ctx).Digits(trim(float64(b)/gib)))
	}
	return lang.T(ctx, "value.megabytes", kitlang.V{"n": lang.Printer(ctx).Digits(trim(float64(max(b, 0)) / (1 << 20)))})
}

// Gigabytes is n, already written, with its unit.
func Gigabytes(ctx context.Context, n string) string {
	return lang.T(ctx, "value.gigabytes", kitlang.V{"n": n})
}

func trim(f float64) string {
	s := fmt.Sprintf("%.2f", math.Round(f*100)/100)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}

// ExtraGigabytes is a whole number of gigabytes on offer.
func ExtraGigabytes(ctx context.Context, n int) string {
	return Gigabytes(ctx, lang.Printer(ctx).Int(int64(n)))
}

// Days is a count of days.
func Days(ctx context.Context, n int) string {
	return lang.T(ctx, "value.days", kitlang.V{"n": lang.Printer(ctx).Int(int64(n))})
}

// DaysLeft says how long a service has: whole days remaining, «کمتر از یک روز»,
// «پایان‌یافته» or «نامحدود» (no end).
func DaysLeft(ctx context.Context, exp *time.Time, now time.Time) string {
	switch {
	case exp == nil:
		return lang.T(ctx, "value.unlimited")
	case !exp.After(now):
		return lang.T(ctx, "value.ended")
	}
	d := int(exp.Sub(now).Hours() / 24)
	if d < 1 {
		return lang.T(ctx, "value.under_a_day")
	}
	return Days(ctx, d)
}

// EffectiveStatus is a service's state at now: one whose end has passed is
// expired whatever the last sync said.
func EffectiveStatus(status string, exp *time.Time, now time.Time) string {
	switch {
	case status == store.SvcRemoved, status == store.SvcDisabled:
		return status
	case status == store.SvcExpired || (exp != nil && !exp.After(now)):
		return store.SvcExpired
	case status == store.SvcLimited, status == store.SvcOnHold:
		return status
	}
	return store.SvcActive
}

// StatusLabel is a service's state as the customer reads it.
func StatusLabel(ctx context.Context, status string, exp *time.Time, now time.Time) string {
	switch EffectiveStatus(status, exp, now) {
	case store.SvcRemoved:
		return fa.Stopped(lang.T(ctx, "status.removed"))
	case store.SvcDisabled:
		return fa.Stopped(lang.T(ctx, "status.disabled"))
	case store.SvcExpired:
		return fa.Stopped(lang.T(ctx, "status.expired"))
	case store.SvcLimited:
		return fa.Grace(lang.T(ctx, "status.limited"))
	case store.SvcOnHold:
		return fa.Pending(lang.T(ctx, "status.on_hold"))
	}
	return fa.Active(lang.T(ctx, "status.active"))
}

// Usage is «used از total» with a percentage when there is a cap.
func Usage(ctx context.Context, used, total int64) string {
	if total <= 0 {
		return lang.T(ctx, "value.usage_unlimited", kitlang.V{"used": size(ctx, used)})
	}
	return lang.T(ctx, "value.usage", kitlang.V{"used": size(ctx, used), "total": Volume(ctx, total),
		"percent": lang.T(ctx, "value.percent", kitlang.V{"n": lang.Printer(ctx).Int(used * 100 / total)})})
}

// Esc escapes text for HTML.
func Esc(s string) string { return botkit.Esc(s) }

// NoLinkAlert tells an admin which panel delivered neither a link nor configs.
func NoLinkAlert(ctx context.Context, panelName, kind, account string) string {
	fix := lang.T(ctx, "admin.no_link.fix")
	if kind == "xui" {
		fix = lang.T(ctx, "admin.no_link.fix_xui")
	}
	return lang.T(ctx, "admin.no_link", kitlang.V{"panel": Esc(panelName), "account": Esc(account), "fix": fix})
}
