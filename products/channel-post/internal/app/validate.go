package app

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// Telegram hard limits (design §11.3), validated before any send so a
// multi-destination publish never fails halfway on a local mistake.
const (
	MaxTextLen    = 4096
	MaxCaptionLen = 1024
	MaxAlbumItems = 10
	MaxButtonRows = 20
	MaxButtonsRow = 8
)

// ValidateContent checks a post body against Telegram limits and link
// safety (http/https/tg only — no javascript:, no data:).
func ValidateContent(c domain.Content) error {
	if strings.TrimSpace(c.Text) == "" && len(c.Media) == 0 {
		return fmt.Errorf("%w: empty post", ErrInvalid)
	}
	limit := MaxTextLen
	if len(c.Media) > 0 {
		limit = MaxCaptionLen
	}
	if utf8.RuneCountInString(c.Text) > limit {
		return fmt.Errorf("%w: text longer than %d", ErrInvalid, limit)
	}
	if len(c.Media) > MaxAlbumItems {
		return fmt.Errorf("%w: album larger than %d", ErrInvalid, MaxAlbumItems)
	}
	for _, m := range c.Media {
		if m.FileID == "" {
			return fmt.Errorf("%w: media without file_id", ErrInvalid)
		}
		switch m.Kind {
		case "photo", "video", "document", "animation":
		default:
			return fmt.Errorf("%w: unknown media kind %q", ErrInvalid, m.Kind)
		}
	}
	if len(c.Buttons) > MaxButtonRows {
		return fmt.Errorf("%w: too many button rows", ErrInvalid)
	}
	for _, row := range c.Buttons {
		if len(row) == 0 || len(row) > MaxButtonsRow {
			return fmt.Errorf("%w: bad button row", ErrInvalid)
		}
		for _, b := range row {
			if strings.TrimSpace(b.Text) == "" || utf8.RuneCountInString(b.Text) > 64 {
				return fmt.Errorf("%w: bad button text", ErrInvalid)
			}
			switch b.Kind {
			case domain.ButtonURL, domain.ButtonAd:
				if !safeURL(b.URL) {
					return fmt.Errorf("%w: unsafe button url", ErrInvalid)
				}
			case domain.ButtonCallback:
				if b.Key == "" || len(b.Key) > 32 || strings.ContainsAny(b.Key, ": \t") {
					return fmt.Errorf("%w: bad callback key", ErrInvalid)
				}
			case domain.ButtonShare, domain.ButtonCopy:
				if b.URL == "" || utf8.RuneCountInString(b.URL) > 256 {
					return fmt.Errorf("%w: bad share/copy payload", ErrInvalid)
				}
			default:
				return fmt.Errorf("%w: unknown button kind", ErrInvalid)
			}
		}
	}
	return nil
}

func safeURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" && u.Scheme != "tg" {
		return false
	}
	switch u.Scheme {
	case "http", "https", "tg":
		return true
	}
	return false
}

// CountButtons counts all buttons in a content.
func CountButtons(c domain.Content) int {
	n := 0
	for _, row := range c.Buttons {
		n += len(row)
	}
	return n
}

// RenderTemplate substitutes {date}, {channel} and caller variables.
func RenderTemplate(text, channelTitle string, vars map[string]string, date string) string {
	r := strings.NewReplacer("{date}", date, "{channel}", channelTitle)
	out := r.Replace(text)
	for k, v := range vars {
		out = strings.ReplaceAll(out, "{"+k+"}", v)
	}
	return out
}
