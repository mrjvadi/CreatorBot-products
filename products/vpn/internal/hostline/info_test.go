package hostline

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestADisplayLineShowsTheAccountAndConnectsNowhere(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	end, past := now.Add(12*24*time.Hour+3*time.Hour), now.Add(-time.Hour)
	text := "{STATUS_EMOJI} {USERNAME} {DATA_USAGE}/{DATA_LIMIT} {DATA_LEFT} {USAGE_PERCENTAGE} {DAYS_LEFT} {EXPIRE_DATE} {NOPE}"
	for name, c := range map[string]struct {
		a    Account
		want string
	}{
		"limited": {Account{Username: "ali", Status: "active", Used: 3 << 30, Total: 10 << 30, Expires: &end, Now: now},
			"✅ ali 3 GB/10 GB 7 GB 30% 12 2027-01-01 {NOPE}"},
		"unlimited": {Account{Username: "ali", Status: "active", Used: 1 << 30, Now: now}, "✅ ali 1 GB/∞ ∞ ∞ ∞ ∞ {NOPE}"},
		"expired": {Account{Username: "ali", Status: "expired", Total: 1 << 30, Used: 1 << 30, Expires: &past, Now: now},
			"⌛ ali 1 GB/1 GB 0 B 100% 0 2026-12-20 {NOPE}"},
		"not started": {Account{Username: "ali", Status: "on_hold", Total: 1 << 30, Now: now}, "🔌 ali 0 B/1 GB 1 GB 0% ∞ - {NOPE}"},
	} {
		link := InfoLink(2, text, c.a)
		u, err := url.Parse(link)
		if err != nil || u.Fragment != c.want {
			t.Errorf("%s: %q (%v), want %q", name, u.Fragment, err, c.want)
		}
		if !IsInfo(link) || u.Host != "127.0.0.1:1" || u.User.Username() != "00000000-0000-4000-8000-000000000002" {
			t.Errorf("%s: %s", name, link)
		}
		if _, ok := parse(link); !ok {
			t.Errorf("%s: an app cannot read it: %s", name, link)
		}
	}
	if InfoLink(1, "x", Account{}) == InfoLink(2, "x", Account{}) {
		t.Error("two lines an app would merge")
	}
	if IsInfo("vless://00000000-0000-4000-8000-000000000000@de.example.com:443?type=ws#a") {
		t.Error("a real config taken for a display line")
	}
	if got := InfoName(strings.Repeat("{USERNAME}", 12), Account{Username: strings.Repeat("u", 32)}); len(got) != infoNameMax {
		t.Errorf("name of %d", len(got))
	}
	for _, bad := range []string{"{SERVER_IP}", "{SERVER_IPV6}", "a {PROTOCOL}", "{TRANSPORT}"} {
		if _, found := ServerVariable(bad); !found {
			t.Errorf("%s accepted", bad)
		}
	}
	if len(InfoVariables()) != 10 {
		t.Errorf("variables %v", InfoVariables())
	}
}

// In a right-to-left text the values keep their own order; a left-to-right
// text is left as it is.
func TestADisplayLineInARightToLeftText(t *testing.T) {
	a := Account{Used: 3 << 30, Total: 10 << 30, Now: time.Now()}
	if got := InfoName("\u0645: {DATA_USAGE} {DATA_LEFT} {DAYS_LEFT}", a); got != "\u0645: \u200e3 GB \u200e7 GB ∞" {
		t.Errorf("right to left: %q", got)
	}
	if got := InfoName("used {DATA_USAGE}", a); got != "used 3 GB" {
		t.Errorf("left to right: %q", got)
	}
}
