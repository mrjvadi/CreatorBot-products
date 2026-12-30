// Package naming is how the bot names what it creates and what an admin may
// call things. Pure: randomness comes in as a parameter.
package naming

import (
	"errors"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// Tokens a username pattern may hold.
const (
	TokenRand = "{rand}" // random letters and digits: what makes the name unique
	TokenTG   = "{tg}"   // the customer's Telegram id
)

// RandLen is how many characters {rand} becomes.
const RandLen = 6

// ErrPattern: the pattern cannot produce a safe, unique username.
var ErrPattern = errors.New("naming: the username pattern is not valid")

// ErrLabel: the text holds emoji or flags, or is empty or too long.
var ErrLabel = errors.New("naming: the label must be plain text without emoji")

// CheckPattern accepts a pattern only if every name it can produce is a valid
// username on every panel: it needs {rand} (without it two sales collide),
// only lower-case letters, digits, underscore and the tokens, and the longest
// expansion (a 15-digit id) fits in 32 characters.
func CheckPattern(pattern string) error {
	if strings.Count(pattern, TokenRand) != 1 {
		return ErrPattern
	}
	worst := strings.ReplaceAll(strings.ReplaceAll(pattern, TokenRand, strings.Repeat("a", RandLen)), TokenTG, strings.Repeat("9", 15))
	if panel.CheckUsername(worst) != nil {
		return ErrPattern
	}
	return nil
}

// Username expands the pattern for one sale. rnd(n) returns n characters of
// [a-z0-9]. The pattern must have passed CheckPattern.
func Username(pattern string, telegramID int64, rnd func(n int) string) string {
	out := strings.ReplaceAll(pattern, TokenTG, strconv.FormatInt(telegramID, 10))
	return strings.ReplaceAll(out, TokenRand, rnd(RandLen))
}

// CheckLabel accepts plain text for a location or title: no emoji, flags or
// pictographs (they do not render the same in every client and the bot adds
// its own marks), no control characters, 1 to max characters.
func CheckLabel(s string, maxLen int) error {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > maxLen {
		return ErrLabel
	}
	for _, r := range s {
		if unicode.IsControl(r) || isPictograph(r) {
			return ErrLabel
		}
	}
	return nil
}

func isPictograph(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF: // emoji blocks, regional-indicator flags
		return true
	case r >= 0x2600 && r <= 0x27BF: // misc symbols, dingbats
		return true
	case r >= 0x2190 && r <= 0x21FF, r >= 0x2B00 && r <= 0x2BFF: // arrows
		return true
	case r == 0x200D, r == 0xFE0F, r == 0x20E3: // joiner, variation selector, keycap
		return true
	}
	return false
}
