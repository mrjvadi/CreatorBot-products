package inbox

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxMessageRunes caps one anonymous message (design §4.1.2: text only,
// bounded length). Well under Telegram's 4096 so the relayed message with
// its header always fits.
const MaxMessageRunes = 1000

// Identity-leak patterns. A message that carries a link, username, phone or
// email is rejected before relay — filtering after relay is impossible,
// since a delivered Telegram message cannot be recalled (design §7.2, §9).
var (
	reLink     = regexp.MustCompile(`(?i)(https?://|www\.|t\.me/|telegram\.me/|@[a-z0-9_]{4,}\b.*\b(bot|channel)\b)`)
	reUsername = regexp.MustCompile(`@[A-Za-z][A-Za-z0-9_]{3,31}\b`)
	reEmail    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	// Phone-like: 9+ digits allowing spaces, dashes and a leading +,
	// including Persian/Arabic digits.
	rePhone = regexp.MustCompile(`\+?[0-9۰-۹٠-٩][0-9۰-۹٠-٩\s\-]{7,}[0-9۰-۹٠-٩]`)
)

// platformBlockedWords is the small built-in floor list; the owner adds
// their own in Settings.BlockedWords. Kept deliberately short and generic:
// the real list is an operations decision per market (design §12.6).
var platformBlockedWords = []string{}

// CleanText strips control characters and collapses excess blank lines.
// The relay always sends this plain text with no entities, so hidden links
// under formatted text cannot survive (design §7.2).
func CleanText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r == '\n' || r == '\t' {
			b.WriteRune(r)
			continue
		}
		if unicode.IsControl(r) {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	return out
}

// ValidateMessage cleans and checks one outgoing anonymous message.
// extraWords are the owner's blocked words. Returns the cleaned text.
func ValidateMessage(text string, extraWords []string) (string, error) {
	clean := CleanText(text)
	if clean == "" {
		return "", ErrEmpty
	}
	if utf8.RuneCountInString(clean) > MaxMessageRunes {
		return "", ErrTooLong
	}
	switch {
	case reEmail.MatchString(clean):
		return "", &FilterError{FilterEmail}
	case reLink.MatchString(clean):
		return "", &FilterError{FilterLink}
	case reUsername.MatchString(clean):
		return "", &FilterError{FilterUsername}
	case rePhone.MatchString(clean):
		return "", &FilterError{FilterPhone}
	}
	lower := strings.ToLower(clean)
	for _, w := range append(append([]string{}, platformBlockedWords...), extraWords...) {
		w = strings.ToLower(strings.TrimSpace(w))
		if w != "" && strings.Contains(lower, w) {
			return "", &FilterError{FilterWord}
		}
	}
	return clean, nil
}
