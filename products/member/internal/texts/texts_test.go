package texts_test

import (
	"strings"
	"testing"

	"github.com/mrjvadi/products/member/internal/lang"
	"github.com/mrjvadi/products/member/internal/texts"
)

func printer(t *testing.T, code string) texts.Printer {
	t.Helper()
	b, err := lang.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return b.Printer(code)
}

func TestAPersonTypedTitleNeverBecomesMarkup(t *testing.T) {
	p := printer(t, "fa")
	evil := `<a href="x">hi</a> & co`
	for name, s := range map[string]string{
		"channel": texts.Channel{Title: evil, OK: true}.Text(p),
		"stats":   texts.Stats{Links: []texts.LinkTotal{{Name: evil, Joined: 1}}}.Text(p),
		"bots":    texts.Bots(p, []string{evil}, true),
	} {
		if strings.Contains(s, "<a ") || strings.Contains(s, "& co") {
			t.Errorf("%s: %q", name, s)
		}
	}
}

func TestNumbersFollowTheLanguage(t *testing.T) {
	h := texts.Home{Channels: 12, Bots: 3, BusUp: true}
	if s := h.Text(printer(t, "fa")); !strings.Contains(s, "12") || strings.ContainsAny(s, "۰۱۲۳۴۵۶۷۸۹") {
		t.Fatal(s)
	}
	if s := h.Text(printer(t, "en")); !strings.Contains(s, "Channels: 12") {
		t.Fatal(s)
	}
}

func TestEveryLossReasonHasItsOwnWordsAndAFix(t *testing.T) {
	p := printer(t, "fa")
	seen := map[string]bool{}
	for _, r := range []string{"removed", "not_admin", "no_invite_right"} {
		if seen[p.T(texts.ReasonKey(r))] || !strings.Contains(p.T(texts.FixKey(r)), "ادمین") {
			t.Errorf("%s: %q %q", r, p.T(texts.ReasonKey(r)), p.T(texts.FixKey(r)))
		}
		seen[p.T(texts.ReasonKey(r))] = true
	}
}

func TestAHealthLineIsAlwaysThere(t *testing.T) {
	p := printer(t, "fa")
	cases := map[string]texts.Home{
		"ارتباط با ربات‌های دیگر قطع است": {Channels: 1},
		"در دسترس نیست":                   {BusUp: true, Channels: 2, Lost: 1},
		"اول ربات را ادمین":               {BusUp: true},
		"همه‌چیز آماده است":               {BusUp: true, Channels: 1},
	}
	for want, h := range cases {
		if !strings.Contains(h.Text(p), want) {
			t.Errorf("%q not in %q", want, h.Text(p))
		}
	}
}

func TestLongTitlesAreClippedOnTheButton(t *testing.T) {
	label := texts.RowLabel(printer(t, "fa"), texts.ChannelRow{Title: strings.Repeat("ک", 100)})
	if n := len([]rune(label)); n > 45 || !strings.HasPrefix(label, "🔴") {
		t.Fatal(n, label)
	}
}
