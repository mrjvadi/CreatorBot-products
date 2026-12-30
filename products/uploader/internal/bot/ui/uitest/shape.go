package uitest

import (
	"fmt"
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// SharedIcons is the icon table of rules/22-bot-ux.md section 4 (one meaning,
// one icon, in every bot).
var SharedIcons = []string{"🏠", "↩️", "💰", "📄", "💳", "🔁", "📤", "📣", "⏸", "🗑", "❓", "🔄", "📋", "🛍", "🤖", "🧾", "♻️", "➕", "▶️", "🌐"}

// UploaderIcons are the icons the uploader added (rules/22 section 4, «از
// آپلودر»): the owner-approved set of spec 2.4 plus the ones its own screens
// use. A new meaning needs a new row in rules/22 first, then here.
var UploaderIcons = []string{
	"🗂", "📁", "🔒", "📊", "👥", "🛡", "⚙️", "💾", "⏱", "🔢", "🔑", "📅", "🖼", "📎", "✏️", "📥", "🔍", "👁",
	"✍️", "📦", "🕘", "🔘", "🧩", "🧰", "🗄", "📜", "✉️", "🚫", "👤", "📌", "🔗", "📈", "💬", "🆕", "🔥", "⭐️", "👋", "⬆️", "⬇️", "👍", "👎",
}

// MarkIcons are state marks that are not menu icons but may lead a title,
// a button or a line: confirm, warning, the status dots, pager arrows.
var MarkIcons = []string{"✅", "⚠️", "⌛", "🟢", "🟡", "🟠", "🔴", "⚪️", "◀"}

var iconSet = func() map[string]bool {
	m := map[string]bool{}
	for _, g := range [][]string{SharedIcons, UploaderIcons, MarkIcons} {
		for _, i := range g {
			m[normIcon(i)] = true
		}
	}
	return m
}()

// IsAllowedIcon reports whether cluster (an icon as written) is in the tables.
func IsAllowedIcon(cluster string) bool { return iconSet[normIcon(cluster)] }

func normIcon(s string) string { return strings.ReplaceAll(s, "️", "") }

// Opts tunes CheckScreen for the few screens that are allowed to differ.
type Opts struct {
	// NavExempt: the last row need not be back/home/cancel (the home screen,
	// a progress screen whose last row is its own action).
	NavExempt bool
	// NoTitle: the message is a result or a note, not a page, so it needs no
	// «<b>icon title</b>» (an error line, a receipt).
	NoTitle bool
	// AllowLatin lists words allowed outside <code> besides the defaults.
	AllowLatin []string
	// MaxLines is the cap on non-empty lines (default 12: «حدود 10» of the
	// guide; a numbered page of 8 items plus title, subtitle and hint is 11).
	MaxLines int
}

// DefaultLatin are the words the guide allows in plain text.
var DefaultLatin = []string{"TON", "json"}

var (
	codeRE  = regexp.MustCompile(`(?s)<(code|pre)[^>]*>.*?</(code|pre)>`)
	tagRE   = regexp.MustCompile(`<[^>]+>`)
	entRE   = regexp.MustCompile(`&(?:[a-z]+|#[0-9]+|#x[0-9a-fA-F]+);`)
	urlRE   = regexp.MustCompile(`(?:https?|tg)://\S+`)
	userRE  = regexp.MustCompile(`@[A-Za-z0-9_]+`)
	latinRE = regexp.MustCompile(`[A-Za-z]+`)
	digitRE = regexp.MustCompile(`[\x{6F0}-\x{6F9}\x{660}-\x{669}]`)
	titleRE = regexp.MustCompile(`^<b>([^<]*)</b>`)
	codeIn  = regexp.MustCompile(`(?s)<code[^>]*>(.*?)</code>`)
)

// visible is the text a person reads as ordinary words: code blocks, tags,
// entities, links and @names removed.
func visible(s string) string {
	s = codeRE.ReplaceAllString(s, " ")
	s = tagRE.ReplaceAllString(s, " ")
	s = entRE.ReplaceAllString(s, " ")
	s = urlRE.ReplaceAllString(s, " ")
	s = userRE.ReplaceAllString(s, " ")
	return s
}

// leadingIcon returns the symbol cluster a string starts with ("" if it starts
// with a letter or digit), and what follows it.
func leadingIcon(s string) (icon, rest string) {
	s = strings.TrimSpace(s)
	i := 0
	for i < len(s) {
		r, n := utf8.DecodeRuneInString(s[i:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) || r == '(' || r == '«' || r == '"' {
			break
		}
		i += n
	}
	return s[:i], strings.TrimSpace(s[i:])
}

// CheckScreen applies the shape rules of the guide (spec section 8 point 3) to
// one message and returns the problems found (empty means fine).
func CheckScreen(text string, kb *tg.InlineKeyboardMarkup, o Opts) []string {
	var bad []string
	add := func(f string, a ...any) { bad = append(bad, fmt.Sprintf(f, a...)) }

	if m := ValidateHTML(text); m != "" {
		add("invalid Telegram HTML: %s", m)
	}
	maxLines := o.MaxLines
	if maxLines == 0 {
		maxLines = 12
	}
	lines := 0
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			lines++
		}
	}
	if lines > maxLines {
		add("%d lines, over %d", lines, maxLines)
	}

	// title: «<b>icon text</b>» with an icon from the tables
	if kb != nil && !o.NoTitle {
		m := titleRE.FindStringSubmatch(text)
		if m == nil {
			add("no <b>icon title</b> at the start")
		} else if icon, _ := leadingIcon(html.UnescapeString(m[1])); icon == "" {
			add("title has no icon: %q", m[1])
		} else if !IsAllowedIcon(icon) {
			add("title icon %q is not in the icon table", icon)
		}
	}

	allowed := map[string]bool{}
	for _, w := range append(append([]string{}, DefaultLatin...), o.AllowLatin...) {
		allowed[w] = true
	}
	checkWords := func(where, s string) {
		v := visible(s)
		for _, w := range latinRE.FindAllString(v, -1) {
			if !allowed[w] {
				add("Latin word %q outside <code> in %s", w, where)
			}
		}
		if d := digitRE.FindString(v); d != "" {
			add("Persian digit in %s: %.40q", where, strings.TrimSpace(v))
		}
	}
	checkWords("text", text)

	if kb == nil {
		return bad
	}
	styled := 0
	for ri, row := range kb.InlineKeyboard {
		chips := true
		for _, b := range row {
			if icon, _ := leadingIcon(b.Text); icon != "" {
				chips = false
			}
		}
		switch {
		case len(row) > 3, len(row) == 3 && !chips:
			add("row %d has %d buttons (max 2; 3 only for icon-less chips)", ri+1, len(row))
		}
		for _, b := range row {
			if b.Style != "" {
				styled++
			}
			if icon, _ := leadingIcon(b.Text); icon != "" && !IsAllowedIcon(icon) {
				add("button %q: icon %q is not in the icon table (or two icons in a row)", b.Text, icon)
			}
			checkWords(fmt.Sprintf("button %q", b.Text), b.Text)
			if len(b.CallbackData) > 64 {
				add("button %q: callback data %d bytes, over 64: %q", b.Text, len(b.CallbackData), b.CallbackData)
			}
			if b.CopyText != nil {
				if n := utf8.RuneCountInString(b.CopyText.Text); n < 1 || n > 256 {
					add("button %q: copy_text is %d characters", b.Text, n)
				}
				if !codeContains(text, b.CopyText.Text) {
					add("button %q copies %q but the text has no <code> with it", b.Text, b.CopyText.Text)
				}
			}
		}
	}
	if styled > 1 {
		add("%d coloured buttons (max 1)", styled)
	}
	if !o.NavExempt && len(kb.InlineKeyboard) > 0 {
		last := kb.InlineKeyboard[len(kb.InlineKeyboard)-1]
		ok := false
		for _, b := range last {
			if b.CallbackData == "a:h" || strings.HasPrefix(b.Text, "↩️") || strings.HasPrefix(b.Text, "🏠") || b.Text == "انصراف" {
				ok = true
			}
		}
		if !ok {
			add("the last row is not navigation (back, home, cancel): %q", last)
		}
	}
	return bad
}

// codeContains reports whether some <code> block of text holds value.
func codeContains(text, value string) bool {
	for _, m := range codeIn.FindAllStringSubmatch(text, -1) {
		if strings.Contains(html.UnescapeString(m[1]), value) {
			return true
		}
	}
	return false
}
