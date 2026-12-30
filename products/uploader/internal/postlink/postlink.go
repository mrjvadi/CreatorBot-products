// Package postlink reads the links Telegram gives to one channel post:
// t.me/name/12 for a public channel, t.me/c/123/12 for a private one.
package postlink

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Post names one message of one channel. Chat is what the Bot API takes as a
// chat: "@name", or the numeric id as text ("-100123").
type Post struct {
	Chat string
	ID   int64
}

var (
	nameRE   = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)
	digitsRE = regexp.MustCompile(`^[0-9]{1,18}$`)
)

// Parse reads one link. ok is false for anything else, including invite links,
// comment links and links to a whole chat.
func Parse(raw string) (Post, bool) {
	u, ok := telegramURL(raw)
	if !ok {
		return Post{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	switch {
	case len(parts) == 2 && nameRE.MatchString(parts[0]):
		return post("@"+parts[0], parts[1])
	case len(parts) == 3 && parts[0] == "c" && digitsRE.MatchString(parts[1]):
		return post("-100"+parts[1], parts[2])
	}
	return Post{}, false
}

// telegramURL accepts a web link to Telegram, with or without its scheme.
func telegramURL(raw string) (*url.URL, bool) {
	s := strings.TrimSpace(raw)
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil {
		return nil, false
	}
	switch strings.ToLower(u.Host) {
	case "t.me", "telegram.me", "www.t.me":
	default:
		return nil, false
	}
	// A comment link points into the discussion group, not at the post.
	if u.Query().Has("comment") || u.Query().Has("thread") {
		return nil, false
	}
	return u, true
}

func post(chat, id string) (Post, bool) {
	if !digitsRE.MatchString(id) {
		return Post{}, false
	}
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil || n <= 0 {
		return Post{}, false
	}
	return Post{Chat: chat, ID: n}, true
}

// Find returns every post link in a message text, in order.
func Find(text string) []Post {
	var out []Post
	for _, f := range strings.Fields(text) {
		if p, ok := Parse(f); ok {
			out = append(out, p)
		}
	}
	return out
}

// SameChat compares two chat references; @names ignore case.
func SameChat(a, b string) bool { return strings.EqualFold(a, b) }
