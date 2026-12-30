// Package uitest is the shared test harness of the uploader bot's UI kit
// (internal/bot/ui): the checks every screen must pass and the writers of
// docs/bot-screens.md. It is a normal package (not _test.go) so the tests of
// all three work packages can import it; it has no dependency on package bot.
package uitest

import (
	"fmt"
	"regexp"
	"strings"
)

// ValidateHTML checks text the way Telegram does in parse_mode=HTML:
// only the supported tags, properly nested and closed, and every other "<",
// ">" and "&" escaped (&lt; &gt; &amp; &quot; or a numeric entity). It
// returns "" when the text is acceptable, otherwise the first problem found.
//
// Supported tags (Bot API "HTML style"): b strong i em u ins s strike del a
// tg-spoiler span(class=tg-spoiler) tg-emoji code pre blockquote.
func ValidateHTML(s string) string {
	allowed := map[string]bool{
		"b": true, "strong": true, "i": true, "em": true, "u": true, "ins": true, "s": true,
		"strike": true, "del": true, "a": true, "tg-spoiler": true, "span": true, "tg-emoji": true,
		"code": true, "pre": true, "blockquote": true,
	}
	var stack []string
	for i := 0; i < len(s); {
		switch s[i] {
		case '<':
			j := strings.IndexByte(s[i:], '>')
			if j < 0 {
				return fmt.Sprintf("unterminated '<' at %d: %.30q", i, s[i:])
			}
			tag := s[i+1 : i+j]
			i += j + 1
			if strings.HasPrefix(tag, "/") {
				name := strings.ToLower(strings.TrimSpace(tag[1:]))
				if !allowed[name] {
					return fmt.Sprintf("unsupported end tag </%s>", name)
				}
				if len(stack) == 0 || stack[len(stack)-1] != name {
					return fmt.Sprintf("end tag </%s> does not match the open tags %v", name, stack)
				}
				stack = stack[:len(stack)-1]
				continue
			}
			m := tagStart.FindStringSubmatch(tag)
			if m == nil {
				return fmt.Sprintf("unsupported start tag <%s>", tag)
			}
			name := strings.ToLower(m[1])
			if !allowed[name] {
				return fmt.Sprintf("unsupported start tag <%s>", name)
			}
			attrs := strings.TrimSpace(m[2])
			switch {
			case name == "span" && attrs != `class="tg-spoiler"`:
				return fmt.Sprintf("span needs class=\"tg-spoiler\": <%s>", tag)
			case name == "a" && !strings.HasPrefix(attrs, "href="):
				return fmt.Sprintf("<a> needs href: <%s>", tag)
			case name != "span" && name != "a" && name != "code" && name != "pre" && name != "tg-emoji" && name != "blockquote" && attrs != "":
				return fmt.Sprintf("<%s> takes no attributes: <%s>", name, tag)
			}
			stack = append(stack, name)
		case '>':
			return fmt.Sprintf("unescaped '>' at %d: %.30q", i, s[max(0, i-10):])
		case '&':
			if !entityRE.MatchString(s[i:]) {
				return fmt.Sprintf("unescaped '&' at %d: %.30q", i, s[i:])
			}
			i++
		default:
			i++
		}
	}
	if len(stack) > 0 {
		return fmt.Sprintf("unclosed tags %v", stack)
	}
	return ""
}

var (
	tagStart = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9-]*)((?:\s+[^<>]*)?)$`)
	entityRE = regexp.MustCompile(`^&(?:lt|gt|amp|quot|#[0-9]+|#x[0-9a-fA-F]+);`)
)
