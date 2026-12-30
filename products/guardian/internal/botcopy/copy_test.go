package botcopy

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/guardian/internal/texts"
)

type rows map[string]string

func (r rows) Settings(context.Context) (map[string]string, error) { return r, nil }
func (r rows) SetSetting(_ context.Context, k, v string) error     { r[k] = v; return nil }

type keys struct{}

func (keys) Render(_ context.Context, s string) string {
	return strings.ReplaceAll(s, "{{currency.btc}}", "64000")
}

func copyOf(t *testing.T, old rows) *Copy {
	t.Helper()
	c, err := New(nil, old, Options{Keys: keys{}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func say(t *testing.T, c *Copy, key string, vals bottext.Values) string {
	t.Helper()
	var out string
	if err := c.Say(context.Background(), 7, key, vals, func(h string) error { out = h; return nil }); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOldWordsKeepTheirMeaning(t *testing.T) {
	c := copyOf(t, rows{
		texts.KeyWelcome: "a < b & {title} <b>x</b> {{currency.btc}}",
		texts.KeyReady:   "Go:\n\n  {title}   now {nope}",
		texts.KeyBtnGet:  "GET",
		texts.KeyHelp:    texts.OldDefaults()[texts.KeyHelp],
	})
	cases := []struct {
		key, want string
		vals      bottext.Values
	}{
		{texts.KeyWelcome, "a &lt; b &amp; {title} &lt;b&gt;x&lt;/b&gt; 64000", nil},
		{texts.KeyReady, "Go: Movie now {nope}", bottext.Values{"title": "Movie"}},
	}
	for _, tc := range cases {
		if got := say(t, c, tc.key, tc.vals); got != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.key, got, tc.want)
		}
	}
	if got := c.Button(context.Background(), texts.KeyBtnGet); got != "GET" {
		t.Error(got)
	}
	// the old default says nothing of its own: the better one is used
	if got := say(t, c, texts.KeyHelp, nil); !strings.Contains(got, "<b>❓ راهنما</b>") {
		t.Error(got)
	}
}

// Words the new rules refuse are kept where they are and the default goes out.
func TestARefusedOldTextFallsBackAndIsKept(t *testing.T) {
	old := rows{texts.KeyWelcome: "\u200b\u200e", texts.KeyBtnGet: "/start now"}
	c := copyOf(t, old)
	if got := say(t, c, texts.KeyWelcome, nil); !strings.Contains(got, "فایل‌های کانال") {
		t.Errorf("the bot must answer with the default: %q", got)
	}
	if got := c.Button(context.Background(), texts.KeyBtnGet); got != "📥 دریافت فایل" {
		t.Error(got)
	}
	if old[texts.KeyWelcome] == "" || old[texts.KeyBtnGet] != "/start now" {
		t.Fatal("a stored text was lost")
	}
}

func TestAValueIsInsertedOnce(t *testing.T) {
	c := copyOf(t, rows{texts.KeyReady: "{title} {{currency.btc}}"})
	got := say(t, c, texts.KeyReady, bottext.Values{"title": "{balance} {{currency.btc}}"})
	if got != "{balance} {{currency.btc}} 64000" {
		t.Fatal(got)
	}
	ctx := WithUser(context.Background(), "{{currency.btc}}", "")
	r, err := c.Render(ctx, texts.KeyWelcome, c.Values(ctx, 7, nil))
	if err != nil || !strings.Contains(strings.ReplaceAll(r.HTML, "\u2060", ""), "{{currency.btc}}") {
		t.Fatal(r, err)
	}
}
