package naming_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/naming"
	"github.com/mrjvadi/products/vpn/internal/panel"
)

func TestOnlyAPatternThatAlwaysMakesASafeUniqueNameIsAccepted(t *testing.T) {
	cases := []struct {
		pattern string
		ok      bool
	}{
		{"vpn_{rand}", true},
		{"u{tg}_{rand}", true},
		{"{rand}", true},
		{"vpn_", false},                             // nothing random: two sales collide
		{"{rand}{rand}", false},                     // ambiguous, doubled
		{"VPN_{rand}", false},                       // upper case is not safe on every panel
		{"vpn-{rand}", false},                       // dash
		{"a b{rand}", false},                        // space
		{strings.Repeat("a", 30) + "{rand}", false}, // too long once expanded
		{"{tg}{tg}_{rand}", false},                  // 30 digits + rand overflows
	}
	for _, c := range cases {
		if err := naming.CheckPattern(c.pattern); (err == nil) != c.ok {
			t.Errorf("CheckPattern(%q) = %v, want ok=%v", c.pattern, err, c.ok)
		}
	}
}

func TestAnExpandedUsernameIsAlwaysAValidPanelUsername(t *testing.T) {
	rnd := func(n int) string { return strings.Repeat("z", n) }
	for _, pat := range []string{"vpn_{rand}", "u{tg}_{rand}"} {
		got := naming.Username(pat, 123456789012345, rnd)
		if err := panel.CheckUsername(got); err != nil {
			t.Errorf("%q expanded to %q: %v", pat, got, err)
		}
	}
	if got := naming.Username("u{tg}_{rand}", 42, rnd); got != "u42_zzzzzz" {
		t.Errorf("got %q", got)
	}
}

func TestALabelWithEmojiOrAFlagIsRefused(t *testing.T) {
	for _, bad := range []string{"", "  ", "آلمان 🇩🇪", "Fast ⚡", "ok👍", "a\x00b", strings.Repeat("x", 70)} {
		if err := naming.CheckLabel(bad, 64); !errors.Is(err, naming.ErrLabel) {
			t.Errorf("CheckLabel(%q) = %v, want ErrLabel", bad, err)
		}
	}
	for _, good := range []string{"آلمان", "Germany - Frankfurt", "هلند 1", "US (East)"} {
		if err := naming.CheckLabel(good, 64); err != nil {
			t.Errorf("CheckLabel(%q) = %v", good, err)
		}
	}
}
