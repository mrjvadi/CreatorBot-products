package botcopy

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/bottext"
)

type fakeKeys struct{}

func (fakeKeys) Render(_ context.Context, text string) string {
	return strings.NewReplacer("{{currency.btc}}", "64000", "{{btc_usd}}", "65000").Replace(text)
}

func say(t *testing.T, c *Copy, key string, vals bottext.Values) string {
	t.Helper()
	var out string
	if err := c.Say(context.Background(), 7, key, vals, func(h string) error { out = h; return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOldOverridesKeepTheirMeaning(t *testing.T) {
	old := settings{
		"welcome":              "<b>سلام</b> قیمت {{currency.btc}} و {{btc_usd}} و {first_name}",
		"text.locked":          "صبر کن {time} <دقیقه> {{btc_usd}} {nope}",
		"warn.text":            "پاک می‌شود: {sec} ثانیه / {min} دقیقه / {time}",
		"text.upload_approved": "تأیید: {code}{link}",
		"menu.search.label":    "بگرد",
	}
	c := Must(old, Options{Keys: fakeKeys{}})
	cases := []struct {
		key  string
		vals bottext.Values
		want string
	}{
		{"welcome", bottext.Values{"first_name": "علی"}, "<b>سلام</b> قیمت 64000 و 65000 و {first_name}"},
		{"text.locked", bottext.Values{"time": "5 دقیقه"}, "صبر کن 5 دقیقه &lt;دقیقه&gt; 65000 {nope}"},
		{"delivery.warn", bottext.Values{"time": "1 دقیقه", "sec": "60", "min": "1"}, "پاک می‌شود: 60 ثانیه / 1 دقیقه / 1 دقیقه"},
		{"text.upload_approved", bottext.Values{"code": "film-1", "link": "لینک: x"}, "تأیید: film-1\nلینک: x"},
	}
	for _, tc := range cases {
		got := say(t, c, tc.key, tc.vals)
		if got = strings.NewReplacer("&#123;", "{", "&#125;", "}").Replace(got); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.key, got, tc.want)
		}
	}
	if got := c.Button(context.Background(), "menu.search.label"); got != "بگرد" {
		t.Errorf("label: %q", got)
	}
	if old["welcome"] == "" || old["text.locked"] != "صبر کن {time} <دقیقه> {{btc_usd}} {nope}" {
		t.Error("the old rows must not change")
	}
}

// A stored text the parser refuses is kept, the default goes out instead and
// the texts page says so.
func TestARefusedOldTextFallsBackAndIsKept(t *testing.T) {
	bad := `<script>alert(1)</script> <b>باز`
	old := settings{"welcome": bad}
	c := Must(old, Options{})
	got := say(t, c, "welcome", bottext.Values{"first_name": "علی"})
	if got == "" || strings.Contains(got, "script") {
		t.Fatalf("the bot must answer with the default: %q", got)
	}
	if old["welcome"] != bad {
		t.Fatal("the stored text was lost")
	}
}

// Values are inserted once: a name that looks like a placeholder or a service
// key stays what the person typed.
func TestAPersonsNameIsNeverExpanded(t *testing.T) {
	for _, src := range []Source{settings{}, settings{"text.locked": "سلام {time} {{btc_usd}}"}} {
		c := Must(src, Options{Keys: fakeKeys{}})
		for _, name := range []string{"{balance}", "{{currency.btc}}", "{time}", "<b>x"} {
			got := say(t, c, "text.locked", bottext.Values{"time": name})
			if strings.Contains(got, "64000") || strings.Contains(got, "<b>x") {
				t.Errorf("%q expanded: %q", name, got)
			}
			if name == "{time}" && !strings.Contains(got, "time") {
				t.Errorf("lost: %q", got)
			}
		}
		got := say(t, c, "wallet.home", bottext.Values{"balance": "{{currency.btc}}", "first_name": "{balance}"})
		if strings.Contains(got, "64000") {
			t.Errorf("expanded: %q", got)
		}
	}
}
