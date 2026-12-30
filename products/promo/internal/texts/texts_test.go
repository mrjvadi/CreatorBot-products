package texts_test

import (
	"strings"
	"testing"

	"github.com/mrjvadi/products/promo/internal/lang"
	"github.com/mrjvadi/products/promo/internal/texts"
)

func TestAPersonTypedTitleNeverBecomesMarkup(t *testing.T) {
	evil := `<a href="x">hi</a> & co`
	for name, s := range map[string]string{
		"detail":  texts.AdRow{Title: evil, State: "active"}.Detail(fa),
		"confirm": texts.ConfirmEnd(fa, evil),
		"stats":   texts.Stats{Top: []texts.TopAd{{Title: evil, Joins: 1}}}.Text(fa),
		"summary": texts.Summary{Title: evil, Where: texts.WhereTags(fa, []string{evil}), When: "x"}.Text(fa),
		"tags":    texts.WizTags(fa, []string{evil}),
	} {
		if strings.Contains(s, "<a ") || strings.Contains(s, "& co") {
			t.Errorf("%s: %q", name, s)
		}
	}
}

func TestNumbersAreWrittenInPersianDigits(t *testing.T) {
	s := texts.Home{Running: 12, Waiting: 3, Bots: 4, BusUp: true}.Text(fa) + texts.Stats{Today: 1250}.Text(fa)
	if !strings.Contains(s, "12") || !strings.Contains(s, "1,250") || strings.ContainsAny(s, "۰۱۲۳۴۵۶۷۸۹") {
		t.Fatal(s)
	}
}

func TestAHealthLineIsAlwaysThere(t *testing.T) {
	cases := map[string]texts.Home{
		"ارتباط با ربات‌های دیگر قطع است": {BusUp: false, Bots: 1},
		"اول ربات‌هایتان":                 {BusUp: true},
		"همه‌چیز آماده است":               {BusUp: true, Bots: 1},
	}
	for want, h := range cases {
		if !strings.Contains(h.Text(fa), want) {
			t.Errorf("%q not in %q", want, h.Text(fa))
		}
	}
}

func TestEveryStateHasItsOwnWords(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range [][2]string{{"active", ""}, {"paused", ""}, {"draft", ""}, {"ended", "joins"}, {"ended", "date"}, {"ended", "manual"}} {
		w := texts.StateWord(fa, c[0], c[1])
		if seen[w] {
			t.Errorf("%v repeats %q", c, w)
		}
		seen[w] = true
	}
}

func TestLongTitlesAreClippedOnTheButton(t *testing.T) {
	label := texts.AdRow{Title: strings.Repeat("ک", 100), State: "active"}.Label(fa)
	if n := len([]rune(label)); n > 45 || !strings.HasPrefix(label, "🟢") {
		t.Fatal(n, label)
	}
}

var fa = func() texts.Printer {
	b, err := lang.New(nil)
	if err != nil {
		panic(err)
	}
	return b.Printer("fa")
}()
