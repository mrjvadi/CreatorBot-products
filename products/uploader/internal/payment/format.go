package payment

import (
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit/fa"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// ── formatting ─────────────────────────────────────────────────────────────

// Money renders an amount for people.
func Money(minor int64, c pay.Currency) string {
	v := pay.FormatPrice(minor, c)
	switch c {
	case pay.IRT:
		return group(v) + " تومان"
	case pay.TON:
		return v + " TON"
	case pay.TRON:
		return v + " TRX"
	default:
		return v + " ستاره"
	}
}

func group(s string) string {
	n := len(s)
	if n <= 3 {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (n-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// LifetimeText is how a subscription or plan that never ends is shown.
const LifetimeText = "نامحدود / همیشگی"

// Until renders a subscription's end for people: a date, or LifetimeText.
func Until(expires time.Time) string {
	if pay.IsForever(expires) {
		return LifetimeText
	}
	return fa.Date(expires)
}

// Duration renders a plan's length: "30 روز" or LifetimeText.
func Duration(days int) string {
	if days == pay.LifetimeDays {
		return LifetimeText
	}
	return strconv.Itoa(days) + " روز"
}
