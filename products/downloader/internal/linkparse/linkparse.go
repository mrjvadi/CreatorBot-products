// Package linkparse extracts and validates Instagram post/reel links.
//
// SSRF guard: the user-supplied URL is NEVER fetched by this product. We
// only parse it, check it against a strict allowlist (https, exact
// instagram.com hosts, no userinfo, no IP literals, no non-standard port,
// only /reel/, /reels/, /p/, /tv/ paths with a well-formed shortcode) and
// hand the shortcode to the central resolver over NATS. Tracking query
// parameters are dropped, which is also what makes cache/dedupe keys stable.
package linkparse

import (
	"errors"
	"net"
	"net/url"
	"regexp"
	"strings"
)

// ErrNotInstagram is returned for anything that is not an allowed link.
var ErrNotInstagram = errors.New("not an instagram post/reel link")

var (
	allowedHosts = map[string]bool{
		"instagram.com":     true,
		"www.instagram.com": true,
		"m.instagram.com":   true,
	}
	// Shortcodes are base64-ish; bound the length to reject junk early.
	shortcodeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{5,30}$`)
	urlRe       = regexp.MustCompile(`https?://[^\s<>"']+`)
	allowedKind = map[string]bool{"reel": true, "reels": true, "p": true, "tv": true}
)

// Link is a validated, normalised link.
type Link struct {
	Source    string // always "instagram" in v1
	Shortcode string
	Kind      string // reel | p | tv
	Canonical string // https://www.instagram.com/<kind>/<shortcode>/
}

// Key is the cache/dedupe key.
func (l Link) Key() string { return l.Source + ":" + l.Shortcode }

// Extract finds the first URL inside free text (a link in the middle of a
// message counts) and validates it.
func Extract(text string) (Link, error) {
	raw := urlRe.FindString(text)
	if raw == "" {
		return Link{}, ErrNotInstagram
	}
	return Parse(strings.TrimRight(raw, ".,)]}>"))
}

// Parse validates one URL strictly. Anything unusual fails closed.
func Parse(raw string) (Link, error) {
	if len(raw) > 512 {
		return Link{}, ErrNotInstagram
	}
	u, err := url.Parse(raw)
	if err != nil {
		return Link{}, ErrNotInstagram
	}
	if u.Scheme != "https" { // no http, no other schemes
		return Link{}, ErrNotInstagram
	}
	if u.User != nil { // no embedded credentials / host confusion
		return Link{}, ErrNotInstagram
	}
	host := strings.ToLower(u.Hostname())
	if net.ParseIP(host) != nil || !allowedHosts[host] {
		return Link{}, ErrNotInstagram
	}
	if p := u.Port(); p != "" && p != "443" {
		return Link{}, ErrNotInstagram
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	// Allow an optional username segment: /<user>/reel/<code>/
	if len(parts) == 3 && allowedKind[parts[1]] {
		parts = parts[1:]
	}
	if len(parts) != 2 || !allowedKind[parts[0]] {
		return Link{}, ErrNotInstagram
	}
	kind := parts[0]
	if kind == "reels" {
		kind = "reel"
	}
	code := parts[1]
	if !shortcodeRe.MatchString(code) {
		return Link{}, ErrNotInstagram
	}
	return Link{
		Source:    "instagram",
		Shortcode: code,
		Kind:      kind,
		Canonical: "https://www.instagram.com/" + kind + "/" + code + "/",
	}, nil
}

// ValidateCDNURL checks a resolver-returned media URL before it is stored
// or handed to Telegram: https only, no IP literal / private host, no
// userinfo. The resolver is trusted but a compromised adapter must not be
// able to point the uploader at the internal network.
func ValidateCDNURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return errors.New("invalid cdn url")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || net.ParseIP(host) != nil ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		host == "localhost" {
		return errors.New("invalid cdn host")
	}
	if p := u.Port(); p != "" && p != "443" {
		return errors.New("invalid cdn port")
	}
	return nil
}
