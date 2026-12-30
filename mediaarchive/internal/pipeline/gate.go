package pipeline

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/mrjvadi/mediaarchive/internal/tg"
)

var (
	reTMe       = regexp.MustCompile(`(?i)(?:https?://)?t\.me/([A-Za-z0-9_+\-/]+)`)
	reCheckText = regexp.MustCompile(`(?i)(joined|check|verify|done|continue|confirm|عضو|تایید|تأیید|بررسی|دریافت|✅)`)
)

// Target is a chat a bot asks the user to join. Invite is kept in memory
// only: a private link is never written down.
type Target struct {
	Join   string // what join receives
	Public bool
}

// GateTargets lists the chats a bot's gate message asks to join: t.me links in
// its url buttons and text, public names and private invites, at most max,
// without duplicates, never another bot.
func GateTargets(m tg.Message, max int) []Target {
	hay := m.Text
	for _, b := range m.Buttons() {
		hay += " " + b.URL
	}
	seen := map[string]bool{}
	var out []Target
	for _, g := range reTMe.FindAllStringSubmatch(hay, -1) {
		t, ok := targetOf(g[1])
		if !ok || seen[t.Join] {
			continue
		}
		seen[t.Join] = true
		if out = append(out, t); len(out) == max {
			break
		}
	}
	return out
}

func targetOf(path string) (Target, bool) {
	path = strings.TrimRight(path, "/")
	switch {
	case strings.HasPrefix(path, "+"):
		return Target{Join: "https://t.me/" + path}, len(path) > 3
	case strings.HasPrefix(strings.ToLower(path), "joinchat/"):
		return Target{Join: "https://t.me/" + path}, len(path) > 12
	}
	name := strings.SplitN(path, "/", 2)[0]
	if i := strings.Index(name, "?"); i >= 0 {
		name = name[:i]
	}
	if len(name) < 4 || strings.HasSuffix(strings.ToLower(name), "bot") {
		return Target{}, false
	}
	return Target{Join: "@" + name, Public: true}, true
}

// CheckButton picks the button that says "I joined, check": a callback
// (non-link) button whose text reads like it, else the only such button.
func CheckButton(m tg.Message) (tg.Button, bool) {
	var plain []tg.Button
	for _, b := range m.Buttons() {
		if b.Kind == "url" || b.Kind == "web_app" || b.Kind == "switch_inline" {
			continue
		}
		if reCheckText.MatchString(b.Text) {
			return b, true
		}
		plain = append(plain, b)
	}
	if len(plain) == 1 {
		return plain[0], true
	}
	return tg.Button{}, false
}

// describe names a target in the transcript without its link.
func (t Target) describe(i int) string {
	if t.Public {
		return fmt.Sprintf("join %d public %s", i+1, t.Join)
	}
	return fmt.Sprintf("join %d invite", i+1)
}
