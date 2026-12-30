package code

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// KindLink is an item that is not a file: an https address delivered as a
// message with one URL button (an unlisted YouTube video, a course page, ...).
// It has no file_id and no token, so it survives a token change like KindRef.
const KindLink Kind = "link"

// LinkPlaceholderFingerprint fills the token column of a link item.
const LinkPlaceholderFingerprint = "0000000000000000"

// Limits of a link item. Telegram's URL button takes up to 2048 bytes of URL
// and about 64 characters of text; a caption becomes the message text (4096).
const (
	MaxLinkURL  = 2000
	MaxLinkText = 40
)

// Default button texts.
const (
	LinkTextYouTube = "تماشا در یوتیوب"
	LinkTextOpen    = "باز کردن لینک"
)

// Link is the address and button of a KindLink item.
type Link struct {
	URL  string
	Text string
}

// ErrBadLink is a link that cannot be delivered; its message says why, in Persian.
var ErrBadLink = errors.New("لینک معتبر نیست")

// ParseLink checks a pasted address and button text. Only https is accepted
// (a button that opens http:// or javascript: is a hazard), with a real host,
// no credentials and no whitespace. An empty text becomes the default for the
// host.
func ParseLink(rawURL, text string) (Link, error) {
	rawURL = strings.TrimSpace(rawURL)
	switch {
	case rawURL == "":
		return Link{}, fmt.Errorf("%w: آدرس خالی است", ErrBadLink)
	case len(rawURL) > MaxLinkURL:
		return Link{}, fmt.Errorf("%w: آدرس بیش از حد بلند است", ErrBadLink)
	case strings.ContainsAny(rawURL, " \t\r\n"):
		return Link{}, fmt.Errorf("%w: آدرس فاصله دارد", ErrBadLink)
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || !strings.Contains(u.Hostname(), ".") {
		return Link{}, fmt.Errorf("%w: فقط آدرس https:// پذیرفته می‌شود", ErrBadLink)
	}
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) > MaxLinkText {
		return Link{}, fmt.Errorf("%w: متن دکمه بیش از %d نویسه است", ErrBadLink, MaxLinkText)
	}
	if text == "" {
		text = DefaultLinkText(u.Hostname())
	}
	return Link{URL: u.String(), Text: text}, nil
}

// DefaultLinkText is the button text for a host.
func DefaultLinkText(host string) string {
	host = strings.TrimPrefix(strings.ToLower(host), "www.")
	if host == "youtu.be" || host == "youtube.com" || strings.HasSuffix(host, ".youtube.com") {
		return LinkTextYouTube
	}
	return LinkTextOpen
}

// IsYouTube reports whether the link points at YouTube.
func (l Link) IsYouTube() bool {
	u, err := url.Parse(l.URL)
	return err == nil && DefaultLinkText(u.Hostname()) == LinkTextYouTube
}

// NewLinkItem builds a link item; the position is set when it is appended.
func NewLinkItem(rawURL, text, caption string) (Item, error) {
	l, err := ParseLink(rawURL, text)
	if err != nil {
		return Item{}, err
	}
	caption = strings.TrimSpace(caption)
	if utf16Len(caption) > MaxCaptionUnits {
		return Item{}, fmt.Errorf("%w: توضیح بیش از %d نویسه است", ErrBadLink, MaxCaptionUnits)
	}
	return Item{Kind: KindLink, Link: l, Caption: caption, TokenFingerprint: LinkPlaceholderFingerprint}, nil
}

func (i Item) validateLink() error {
	if i.Position < 0 {
		return fmt.Errorf("code: item position %d is negative", i.Position)
	}
	_, err := ParseLink(i.Link.URL, i.Link.Text)
	return err
}
