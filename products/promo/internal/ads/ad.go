// Package ads is the domain of the promo bot's join buttons: what an ad is,
// whether it is valid, which connected bots it reaches, what plan a bot gets
// and how an ad moves between states. Pure: no clock, network or database;
// time is always a parameter.
package ads

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
)

// Style is how the button is painted.
type Style string

// The three styles.
const (
	StyleDefault Style = "default"
	StylePrimary Style = "primary"
	StyleSuccess Style = "success"
)

// TargetKind says which connected bots an ad reaches.
type TargetKind string

// The three ways to choose.
const (
	TargetAll  TargetKind = "all"
	TargetTags TargetKind = "tags"
	TargetBots TargetKind = "bots"
)

// Limits of one ad.
const (
	MaxTitle      = 128
	MaxLabel      = linkv1.MaxButtonTitle
	MaxPriority   = 100
	MaxStopJoins  = 1_000_000
	MaxTargetRefs = 200
)

// ErrInvalid is returned for every refused ad; the wrapped text says which
// field, in words for the log (the panel shows its own sentence per Field).
var ErrInvalid = errors.New("ads: invalid ad")

// FieldError names the field that was refused.
type FieldError struct {
	Field  string
	Reason string
}

func (e *FieldError) Error() string { return fmt.Sprintf("ads: %s: %s", e.Field, e.Reason) }

// Is makes errors.Is(err, ErrInvalid) true for every FieldError.
func (e *FieldError) Is(target error) bool { return target == ErrInvalid }

func bad(field, reason string) error { return &FieldError{Field: field, Reason: reason} }

// Target is who gets the ad: nobody is named for All, tag ids for Tags and
// link addresses for Bots.
type Target struct {
	Kind TargetKind `json:"kind"`
	Tags []int32    `json:"tags"`
	Bots []string   `json:"bots"`
}

// Spec is everything an editor sets on an ad.
type Spec struct {
	// ChatID is the channel the button leads to; 0 for a plain link.
	ChatID    int64
	Title     string
	URL       string
	Label     string
	Style     Style
	Mandatory bool
	Target    Target
	// Windows are the daily windows (Tehran); none means always.
	Windows []linkv1.Window
	// StartsMs and EndsMs are unix milliseconds; 0 means no bound.
	StartsMs, EndsMs int64
	Priority         int
	StopAfterJoins   int
	// StopAfterViews ends the ad once this many people saw its button.
	StopAfterViews int
}

var (
	urlPattern = regexp.MustCompile(`^https://t\.me/\S+$`)
	addrRe     = regexp.MustCompile(`^[a-z2-7]{26}$`)
)

// DefaultLabel is the button text when the editor gives none.
func DefaultLabel(title string) string {
	return clip("عضویت در "+title, MaxLabel)
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}

// ClipLabel cuts a button's text to what a client shows.
func ClipLabel(s string) string { return clip(s, MaxLabel) }

// Normalize trims the text, fills the default label and style, orders the
// target lists and refuses anything a client could not show or check. The
// result is what gets stored.
func (s Spec) Normalize() (Spec, error) {
	s.Title, s.URL, s.Label = strings.TrimSpace(s.Title), strings.TrimSpace(s.URL), strings.TrimSpace(s.Label)
	if s.Style == "" {
		s.Style = StyleDefault
	}
	if s.Label == "" && s.Title != "" {
		s.Label = DefaultLabel(s.Title)
	}
	if err := s.checkText(); err != nil {
		return Spec{}, err
	}
	if err := s.checkWhen(); err != nil {
		return Spec{}, err
	}
	t, err := s.Target.normalize()
	if err != nil {
		return Spec{}, err
	}
	s.Target = t
	return s, nil
}

func (s Spec) checkText() error {
	switch {
	case s.ChatID > 0:
		return bad("chat_id", "a chat id is negative")
	case s.Title == "" || utf8.RuneCountInString(s.Title) > MaxTitle:
		return bad("title", fmt.Sprintf("1 to %d characters", MaxTitle))
	case !urlPattern.MatchString(s.URL) || len(s.URL) > linkv1.MaxButtonURL:
		return bad("url", "must be a https://t.me/ link")
	case utf8.RuneCountInString(s.Label) > MaxLabel:
		return bad("label", fmt.Sprintf("at most %d characters", MaxLabel))
	case s.Style != StyleDefault && s.Style != StylePrimary && s.Style != StyleSuccess:
		return bad("style", "unknown style")
	case s.Mandatory && s.ChatID == 0:
		return bad("mandatory", "a mandatory ad needs a channel to check")
	}
	return nil
}

func (s Spec) checkWhen() error {
	if len(s.Windows) > linkv1.MaxWindows {
		return bad("windows", fmt.Sprintf("at most %d", linkv1.MaxWindows))
	}
	for _, w := range s.Windows {
		if err := w.Validate(); err != nil {
			return bad("windows", "days and minutes out of range")
		}
	}
	switch {
	case s.StartsMs < 0 || s.EndsMs < 0 || (s.StartsMs > 0 && s.EndsMs > 0 && s.EndsMs <= s.StartsMs):
		return bad("dates", "the end must be after the start")
	case s.Priority < 0 || s.Priority > MaxPriority:
		return bad("priority", fmt.Sprintf("0 to %d", MaxPriority))
	}
	return s.checkStops()
}

func (s Spec) checkStops() error {
	switch {
	case s.StopAfterJoins < 0 || s.StopAfterJoins > MaxStopJoins:
		return bad("stop_after_joins", "out of range")
	case s.StopAfterViews < 0 || s.StopAfterViews > MaxStopJoins:
		return bad("stop_after_views", "out of range")
	}
	return nil
}

func (t Target) normalize() (Target, error) {
	switch t.Kind {
	case "", TargetAll:
		if len(t.Tags) > 0 || len(t.Bots) > 0 {
			return Target{}, bad("target", "all bots takes no list")
		}
		return Target{Kind: TargetAll, Tags: []int32{}, Bots: []string{}}, nil
	case TargetTags:
		return t.normalizeTags()
	case TargetBots:
		return t.normalizeBots()
	}
	return Target{}, bad("target", "unknown kind")
}

func (t Target) normalizeTags() (Target, error) {
	if len(t.Tags) == 0 || len(t.Tags) > MaxTargetRefs || len(t.Bots) > 0 {
		return Target{}, bad("target", "name 1 to 200 tags")
	}
	return Target{Kind: TargetTags, Tags: uniqueSorted(t.Tags), Bots: []string{}}, nil
}

func (t Target) normalizeBots() (Target, error) {
	if len(t.Bots) == 0 || len(t.Bots) > MaxTargetRefs || len(t.Tags) > 0 {
		return Target{}, bad("target", "name 1 to 200 bots")
	}
	for _, b := range t.Bots {
		if !addrRe.MatchString(b) {
			return Target{}, bad("target", "not a bot address")
		}
	}
	return Target{Kind: TargetBots, Tags: []int32{}, Bots: uniqueSorted(t.Bots)}, nil
}

func uniqueSorted[T int32 | string](in []T) []T {
	seen := make(map[T]bool, len(in))
	out := make([]T, 0, len(in))
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// InviteName is the name of the invite link for one (ad, bot number): short
// enough for the 32 characters Telegram allows, and the same every time.
func InviteName(adID, botNum int32) string { return fmt.Sprintf("p%db%d", adID, botNum) }
