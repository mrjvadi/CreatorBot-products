package ui

import (
	"fmt"
	"regexp"
	"strings"
)

// Callback data (spec section 6): <domain>:<verb>[:<arg>[:<arg>]], at most 64
// bytes (Telegram's limit). Domains are letters (a c n tx se st pl ad bk u in
// and the older fd gl bc uq rst pay pa); verbs are one to three letters.
//
// Arguments never carry a slug. A code is addressed by its short id
// (code.ID): the id is generated as "c"+16 hex (or, on old rows, "c"+17
// digits), so it is short, but a backup restore can import an id from a file,
// which is why Data validates every argument instead of trusting the caller.
const (
	// MaxData is Telegram's cap on callback_data, in bytes.
	MaxData = 64
	// MaxArg is the longest single argument. The longest real one is a code id
	// (18 chars); 32 leaves room and keeps three of them inside 64 bytes.
	MaxArg = 32

	// HomeData opens the admin home (S01); «🏠 منوی اصلی» sends it.
	HomeData = "a:h"
)

var (
	argRE    = regexp.MustCompile(`^[A-Za-z0-9_.~-]{1,32}$`)
	domainRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,5}$`)
	verbRE   = regexp.MustCompile(`^[a-z0-9]{1,4}$`)
)

// Data builds callback data. It reports an error (and the caller must not send
// the button) when a part has the wrong shape or the whole is over 64 bytes.
// Use "-" for "no value" in the middle of a list; arguments cannot be empty.
func Data(domain, verb string, args ...string) (string, error) {
	if !domainRE.MatchString(domain) {
		return "", fmt.Errorf("ui: bad callback domain %q", domain)
	}
	if !verbRE.MatchString(verb) {
		return "", fmt.Errorf("ui: bad callback verb %q", verb)
	}
	var b strings.Builder
	b.WriteString(domain + ":" + verb)
	for _, a := range args {
		if !argRE.MatchString(a) {
			return "", fmt.Errorf("ui: callback argument %q must be 1-%d of letters, digits, _ . ~ -", a, MaxArg)
		}
		b.WriteString(":" + a)
	}
	if b.Len() > MaxData {
		return "", fmt.Errorf("ui: callback data is %d bytes, over %d: %q", b.Len(), MaxData, b.String())
	}
	return b.String(), nil
}

// D is Data for screens: it panics on a malformed or over-long value, which is
// a bug in the screen and is caught by the harness the first time the screen
// is built (never at a user, because Handle recovers and logs).
func D(domain, verb string, args ...string) string {
	s, err := Data(domain, verb, args...)
	if err != nil {
		panic(err)
	}
	return s
}

// Parsed is a parsed callback: Domain "c", Verb "s", Args ["c0123", "ad", "5"].
type Parsed struct {
	Domain string
	Verb   string
	Args   []string
}

// Parse splits callback data. ok is false when there is no domain and verb.
// It is lenient on purpose (old buttons such as "dc:y:summer" and
// "check:slug" must still parse); validation is Data's job.
func Parse(data string) (Parsed, bool) {
	parts := strings.Split(data, ":")
	if len(parts) < 2 || parts[0] == "" {
		return Parsed{}, false
	}
	return Parsed{Domain: parts[0], Verb: parts[1], Args: parts[2:]}, true
}

// Arg is argument i, or "" when absent.
func (p Parsed) Arg(i int) string {
	if i < 0 || i >= len(p.Args) {
		return ""
	}
	return p.Args[i]
}

// ValidArg reports whether s can be a callback argument (a code id, a folder
// id, a number). Check ids that come from outside (restore) with it.
func ValidArg(s string) bool { return argRE.MatchString(s) }
