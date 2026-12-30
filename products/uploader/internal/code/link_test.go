package code

import (
	"errors"
	"strings"
	"testing"
)

func TestParseLinkAcceptsHTTPSOnly(t *testing.T) {
	for _, bad := range []string{"", "http://youtu.be/x", "javascript:alert(1)", "ftp://a.com/x", "https://", "https://localhost/x",
		"https://user:pw@a.com/x", "https://a.com/a b", "https://a.com/" + strings.Repeat("x", MaxLinkURL)} {
		if _, err := ParseLink(bad, ""); !errors.Is(err, ErrBadLink) {
			t.Errorf("%q must be refused, got %v", bad, err)
		}
	}
	if _, err := ParseLink("https://a.com/x", strings.Repeat("ب", MaxLinkText+1)); err == nil {
		t.Error("a long button text must be refused")
	}
}

func TestParseLinkDefaultButtonText(t *testing.T) {
	for url, want := range map[string]string{
		"https://youtu.be/abc":                    LinkTextYouTube,
		"https://www.youtube.com/watch?v=abc":     LinkTextYouTube,
		"https://m.youtube.com/watch?v=abc":       LinkTextYouTube,
		"https://example.com/course":              LinkTextOpen,
		"https://notyoutube.com/watch?v=youtu.be": LinkTextOpen,
	} {
		l, err := ParseLink(url, "")
		if err != nil || l.Text != want {
			t.Errorf("%s: %+v %v, want %q", url, l, err, want)
		}
	}
	if l, _ := ParseLink("https://a.com/x", "  برو  "); l.Text != "برو" {
		t.Errorf("an explicit text wins: %q", l.Text)
	}
}

func TestLinkItemIsValidAndAlwaysDeliverable(t *testing.T) {
	it, err := NewLinkItem("https://youtu.be/abc", "", "قسمت 1")
	if err != nil {
		t.Fatal(err)
	}
	if err := it.Validate(); err != nil {
		t.Fatal(err)
	}
	c := Code{Slug: "s", Items: []Item{it}}
	if err := c.DeliverableWith("ffffffffffffffff"); err != nil {
		t.Fatalf("a link needs no token: %v", err)
	}
	bad := it
	bad.Link.URL = "http://x.com"
	if bad.Validate() == nil {
		t.Fatal("an http link must not validate")
	}
	r := Render(RenderInput{Code: Code{Slug: "s", Items: []Item{it}}, Settings: DeliverySettings{Signature: "sig", SignatureOn: true}})
	if r.Trailer != "sig" {
		t.Fatalf("a link cannot carry the signature, it goes to the trailer: %+v", r)
	}
}
