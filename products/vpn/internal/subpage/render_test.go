package subpage

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBytes(t *testing.T) {
	for _, c := range []struct {
		n    int64
		code string
		want string
	}{{0, "en", "0 B"}, {1536, "en", "2 KB"}, {5 << 20, "en", "5 MB"}, {3 << 30, "en", "3 GB"}, {(3 << 30) / 2 * 3, "en", "4.5 GB"}, {50 << 30, "fa", "50 GB"}, {(3 << 30) / 2, "fa", "1.5 GB"}, {2 << 40, "en", "2 TB"}} {
		if got := Bytes(c.n, c.code); got != c.want {
			t.Errorf("Bytes(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}

func TestCustomLookIgnoresBadColors(t *testing.T) {
	v := View{Style: Style{Look: LookCustom, Accent: "url(javascript:x)", Background: "#12345", Foreground: "red;}"}, Lang: "en"}
	out, err := Render(v)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"javascript", "red;}", "#12345\""} {
		if strings.Contains(string(out), bad) {
			t.Errorf("a bad color reached the page: %s", bad)
		}
	}
}

// The page follows the bot's language; the visitor's switch still wins.
func TestThePageSpeaksTheViewsLanguage(t *testing.T) {
	for code, want := range map[string][]string{"fa": {`lang="fa" dir="rtl"`, "لینک اشتراک", "?lang=en"},
		"en": {`lang="en" dir="ltr"`, "Subscription link", "?lang=fa"}} {
		h := &Handler{Options: Options{Language: func(context.Context) string { return code }}}
		got := h.pickLang(httptest.NewRequest("GET", "/s/x", nil))
		out, err := Render(View{Lang: got, Link: "https://example.com/s/x", LangSwitch: "?lang=" + next(got).Code})
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if !strings.Contains(string(out), w) {
				t.Fatal(code, "lacks", w)
			}
		}
	}
}
