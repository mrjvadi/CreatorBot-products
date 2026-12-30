package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// NavKind is what pressing a bot button leads to, as far as its label says.
type NavKind int

const (
	// NavNone — not a way to more files (a check button, a share, an ad).
	NavNone NavKind = iota
	// NavEpisode — an episode, maybe in a quality.
	NavEpisode
	// NavQuality — a quality of what is shown.
	NavQuality
	// NavSeason — a season's list of episodes.
	NavSeason
	// NavPage — the next page of a list.
	NavPage
)

// NavButton is a button that may lead to more files.
type NavButton struct {
	tg.Button
	Kind    NavKind
	Season  int
	Episode int
	Quality string
}

// rePageNext matches the labels of a forward page button: words, arrows and
// «page N». Back buttons are never pressed.
var rePageNext = regexp.MustCompile(`(?i)^\W*(?:بعدی|صفحه\s*(?:بعد|\d+)|next|more|بیشتر|page\s*\d+|[»›▶⏭➡>]+|\d+\s*/\s*\d+\s*[»›▶⏭➡>]+)\W*$`)

// ClassifyButton reads a label. A label that parses as an episode is an
// episode (its season and quality come with it); a lone season or quality
// says so; a forward-page label is a page.
func ClassifyButton(b tg.Button) NavButton {
	nb := NavButton{Button: b}
	if b.Kind == "url" || b.Kind == "web_app" || b.Kind == "switch_inline" {
		return nb
	}
	label := strings.TrimSpace(b.Text)
	m := parse.Parse(label)
	switch {
	case m.Episode > 0:
		nb.Kind, nb.Season, nb.Episode, nb.Quality = NavEpisode, m.Season, m.Episode, m.Quality
	case m.Season > 0:
		nb.Kind, nb.Season = NavSeason, m.Season
	case m.Quality != "" && letterCount(label) <= 12:
		nb.Kind, nb.Quality = NavQuality, m.Quality
	case rePageNext.MatchString(parse.Normalize(label)):
		nb.Kind = NavPage
	}
	return nb
}

func letterCount(s string) int { return len([]rune(strings.Join(strings.Fields(s), ""))) }

// NavButtons lists the buttons of a message that may lead to more files, in
// reading order.
func NavButtons(m tg.Message) []NavButton {
	var out []NavButton
	for _, b := range m.Buttons() {
		if nb := ClassifyButton(b); nb.Kind != NavNone {
			out = append(out, nb)
		}
	}
	return out
}

// Screen is a short id of what a message's buttons say. A bot that edits one
// message into its next page changes it, so the same label on the next page is
// a different button.
func Screen(m tg.Message) string {
	h := sha256.New()
	for _, b := range m.Buttons() {
		h.Write([]byte(b.Text + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// ClickKey identifies one button of one screen of one message.
func ClickKey(m tg.Message, b NavButton) string {
	return itoa(m.ID) + "|" + Screen(m) + "|" + b.Text
}

// prefer orders what to press first: episodes, then qualities, then seasons,
// the next page last (a page is only opened when nothing on this one is left).
func (k NavKind) prefer() int {
	switch k {
	case NavEpisode:
		return 0
	case NavQuality:
		return 1
	case NavSeason:
		return 2
	}
	return 3
}
