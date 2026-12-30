package subpage

import (
	"fmt"
	"strconv"
	"time"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/jalali"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// ToJalali converts a Gregorian date to the Solar Hijri calendar.
func ToJalali(y, m, d int) (jy, jm, jd int) { return jalali.FromGregorian(y, m, d) }

// FormatDate writes t (in loc) as the calendar of the language code does:
// «14 دی 1405», or «2026-12-20».
func FormatDate(t time.Time, loc *time.Location, code string) string {
	t = t.In(loc)
	p := lang.Own.Bundle().Printer(code)
	if p.Lang.Calendar != kitlang.Persian {
		return t.Format("2006-01-02")
	}
	jy, jm, jd := ToJalali(t.Year(), int(t.Month()), t.Day())
	return p.Digits(fmt.Sprintf("%d %s %d", jd, p.T("month.persian."+strconv.Itoa(jm)), jy))
}
