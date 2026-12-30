package banner

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Limits of link buttons: a row of Telegram holds up to eight, a keyboard
// stays readable with far fewer.
const (
	MaxButtonRows   = 5
	MaxButtonsInRow = 3
	maxButtonText   = 64
	maxButtonURL    = 512
)

// FieldError names the field a value was refused for; the panel puts the
// message next to that field.
type FieldError struct {
	Field string
	Why   string
}

func (e *FieldError) Error() string { return fmt.Sprintf("banner: %s: %s", e.Field, e.Why) }

// buttonStyle is one of Telegram's button colours, or none.
func buttonStyle(s string) bool {
	switch s {
	case "", "primary", "success", "danger":
		return true
	}
	return false
}

// emojiID is empty or the digits of a custom emoji id.
func emojiID(s string) bool {
	return len(s) <= 24 && strings.Trim(s, "0123456789") == ""
}

// HasIcons reports whether a keyboard shows a custom emoji on a button.
func HasIcons(rows [][]Button) bool {
	for _, row := range rows {
		for _, b := range row {
			if b.Icon != "" {
				return true
			}
		}
	}
	return false
}

// ValidateButtons accepts rows of https link buttons within the limits.
func ValidateButtons(rows [][]Button) error {
	if len(rows) > MaxButtonRows {
		return &FieldError{"buttons", "too many rows"}
	}
	for _, row := range rows {
		if len(row) == 0 || len(row) > MaxButtonsInRow {
			return &FieldError{"buttons", "a row holds one to three buttons"}
		}
		for _, b := range row {
			n := utf8.RuneCountInString(strings.TrimSpace(b.Text))
			switch {
			case !buttonStyle(b.Style) || !emojiID(b.Icon):
				return &FieldError{"buttons", "unknown colour or icon"}
			case n < 1 || utf8.RuneCountInString(b.Text) > maxButtonText:
				return &FieldError{"buttons", "text length"}
			case !strings.HasPrefix(b.URL, "https://") || len(b.URL) > maxButtonURL || strings.ContainsAny(b.URL, " \n\t"):
				return &FieldError{"buttons", "url must be https"}
			}
		}
	}
	return nil
}
