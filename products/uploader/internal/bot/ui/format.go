package ui

import (
	"fmt"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit/fa"
)

// Int is a count with its thousands separated: 1,240.
func Int(n int64) string { return fa.Int(n) }

// Money is an amount in minor units: Money(150000, 0, "تومان") is
// "150,000 تومان". asset may be empty.
func Money(minor int64, decimals int, asset string) string { return fa.Amount(minor, decimals, asset) }

// Jalali is the date: «15 آبان 1405».
func Jalali(t time.Time) string { return fa.Date(t) }

// JalaliTime is the date with the time: «15 آبان 1405، 14:30».
func JalaliTime(t time.Time) string { return fa.DateTime(t) }

// Relative is «3 روز دیگر», «دیروز», «2 ساعت پیش»; beyond a month, the date.
func Relative(t, now time.Time) string { return fa.Relative(t, now) }

// Minutes writes a duration given in minutes the way a person says it:
// «1 دقیقه», «30 دقیقه», «1 ساعت», «24 ساعت», «3 روز». 0 is «خاموش».
func Minutes(m int) string {
	switch {
	case m <= 0:
		return "خاموش"
	case m < 60:
		return fmt.Sprintf("%d دقیقه", m)
	case m < 1440 || m%1440 != 0:
		if m%60 == 0 {
			return fmt.Sprintf("%d ساعت", m/60)
		}
		return fmt.Sprintf("%d دقیقه", m)
	default:
		return fmt.Sprintf("%d روز", m/1440)
	}
}

// Hours is Minutes for a value stored in hours (expiry): 0 is «بدون انقضا».
func Hours(h int) string {
	switch {
	case h <= 0:
		return "بدون انقضا"
	case h%24 == 0:
		return fmt.Sprintf("%d روز", h/24)
	default:
		return fmt.Sprintf("%d ساعت", h)
	}
}

// PageOf is «صفحهٔ 1 از 4» for the 0-based page cur of total pages.
func PageOf(cur, total int) string {
	return fmt.Sprintf("صفحهٔ %d از %d", cur+1, total)
}

// Status prefixes a label with its coloured dot (fa.DotActive ...).
func Status(dot, label string) string { return fa.Status(dot, label) }

// Status dots (rules/22 section 4); the label always stays next to them.
const (
	DotActive    = fa.DotActive
	DotPending   = fa.DotPending
	DotGrace     = fa.DotGrace
	DotStopped   = fa.DotStopped
	DotCancelled = fa.DotCancelled
)

// Seconds formats an auto-delete delay, with zero meaning off.
func Seconds(seconds int) string {
	if seconds == 0 {
		return "خاموش"
	}
	return Int(int64(seconds)) + " ثانیه"
}
