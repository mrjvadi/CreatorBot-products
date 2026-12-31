// Package mask keeps sensitive delivery data out of logs and panels:
// gift codes, SMS codes, phone numbers and usernames are only ever shown
// masked outside the single delivery message to the buyer.
package mask

import "strings"

// Secret masks all but the last two runes: "ABCD-EFGH" -> "•••-••GH" style
// output is intentionally not reconstructable.
func Secret(s string) string {
	r := []rune(s)
	if len(r) <= 2 {
		return "••"
	}
	return strings.Repeat("•", len(r)-2) + string(r[len(r)-2:])
}

// Username keeps the first letter: "@alice" -> "@a•••".
func Username(u string) string {
	r := []rune(strings.TrimPrefix(u, "@"))
	if len(r) == 0 {
		return "@•••"
	}
	return "@" + string(r[0]) + "•••"
}

// Phone keeps country-ish prefix and last two digits.
func Phone(p string) string {
	r := []rune(p)
	if len(r) <= 5 {
		return "•••"
	}
	return string(r[:3]) + "•••" + string(r[len(r)-2:])
}
