package hostline

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// A display line is a config that only shows its name in an app's list. It
// points at the customer's own machine, port 1, where nothing listens: it can
// reach nobody and needs no name to be resolved. The id is not a secret.
// InfoHost and InfoPort are that address.
const (
	InfoHost   = "127.0.0.1"
	InfoPort   = 1
	infoServer = InfoHost + ":1"
	infoID     = "00000000-0000-4000-8000-"
	// infoNameMax bounds a name after its variables were written out.
	infoNameMax = 200
)

// serverVariables speak about a line's server, which a display line has none of.
func serverVariables() []string { return []string{"SERVER_IP", "SERVER_IPV6", "PROTOCOL", "TRANSPORT"} }

// InfoVariables are the variables a display line may use.
func InfoVariables() []string {
	return slices.DeleteFunc(Variables(), func(v string) bool { return slices.Contains(serverVariables(), v) })
}

// ServerVariable is the first variable in text that a display line cannot have.
func ServerVariable(text string) (string, bool) {
	for _, v := range serverVariables() {
		if strings.Contains(text, "{"+v+"}") {
			return v, true
		}
	}
	return "", false
}

// InfoName is the text of a display line as an app will show it.
func InfoName(text string, account Account) string {
	name := []rune(clean(Expand(text, inReadingOrder(text, account.values("", "", "")))))
	return string(name[:min(len(name), infoNameMax)])
}

// inReadingOrder marks the values that start with a digit as left to right
// when the text around them is not: an app would show "GB 3.2" and a date
// backwards otherwise. The mark (U+200E) is invisible.
func inReadingOrder(text string, values map[string]string) map[string]string {
	rightToLeft := func(r rune) bool { return unicode.In(r, unicode.Arabic, unicode.Hebrew) }
	if !strings.ContainsFunc(text, rightToLeft) {
		return values
	}
	for name, v := range values {
		if v != "" && v[0] >= '0' && v[0] <= '9' {
			values[name] = "\u200e" + v
		}
	}
	return values
}

// InfoLink is the n-th display line of a list; n keeps the ids apart, so that
// no app takes two for one.
func InfoLink(n int, text string, account Account) string {
	last := strconv.Itoa(n)
	if len(last) > 12 {
		last = last[len(last)-12:]
	}
	id := infoID + strings.Repeat("0", 12-len(last)) + last
	u := url.URL{Scheme: "vless", User: url.User(id), Host: infoServer,
		RawQuery: "encryption=none&security=none&type=tcp", Fragment: InfoName(text, account)}
	return u.String()
}

// DisplayLink is the line a display host makes: its name with the account's
// values of this fetch, on the local address, with a made-up id.
func DisplayLink(h Host, account Account) string {
	n := int(h.ID)
	if n <= 0 {
		n = 1
	}
	text := h.Remark
	if !strings.Contains(text, "نمایشی") && !strings.Contains(strings.ToLower(text), "display") {
		text = "نمایشی | " + text
	}
	text = strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + (r - '۰')
		case r >= '٠' && r <= '٩':
			return '0' + (r - '٠')
		}
		return r
	}, text)
	// Its id lives in its own namespace, apart from display lines of a sub.
	id := infoID + fmt.Sprintf("f%011x", n&0xfffffffffff)
	u := url.URL{Scheme: "vless", User: url.User(id), Host: infoServer,
		RawQuery: "encryption=none&security=none&type=tcp", Fragment: InfoName(text, account)}
	return u.String()
}

// IsInfo reports whether a share link is a display line.
func IsInfo(link string) bool {
	return strings.HasPrefix(link, "vless://"+infoID) && strings.Contains(link, "@"+infoServer+"?")
}
