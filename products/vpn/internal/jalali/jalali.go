// Package jalali converts to the Solar Hijri calendar.
package jalali

// FromGregorian converts a Gregorian date (the arithmetic algorithm of
// Borkowski, valid for 1901–2099 and beyond).
func FromGregorian(y, m, d int) (jy, jm, jd int) {
	gdm := [...]int{0, 31, 59, 90, 120, 151, 181, 212, 243, 273, 304, 334}
	gy2 := y
	if m > 2 {
		gy2 = y + 1
	}
	days := 355666 + 365*y + (gy2+3)/4 - (gy2+99)/100 + (gy2+399)/400 + d + gdm[m-1]
	jy = -1595 + 33*(days/12053)
	days %= 12053
	jy += 4 * (days / 1461)
	days %= 1461
	if days > 365 {
		jy += (days - 1) / 365
		days = (days - 1) % 365
	}
	if days < 186 {
		jm, jd = 1+days/31, 1+days%31
	} else {
		jm, jd = 7+(days-186)/30, 1+(days-186)%30
	}
	return
}
