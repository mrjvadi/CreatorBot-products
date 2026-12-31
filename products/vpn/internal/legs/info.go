package legs

import (
	"slices"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// woven puts the display lines among the panels' in the sub's order; nil when
// the panels give none, so that they never go out alone.
func woven(perLine [][]string, info []store.PlacedInfo, account hostline.Account) []string {
	if !slices.ContainsFunc(perLine, func(l []string) bool { return len(l) > 0 }) {
		return nil
	}
	var out []string
	next := 0
	for i := 0; i <= len(perLine); i++ {
		for ; next < len(info) && info[next].After <= i; next++ {
			out = append(out, hostline.InfoLink(next+1, info[next].Text, account))
		}
		if i < len(perLine) {
			out = appendNew(out, perLine[i])
		}
	}
	return out
}
