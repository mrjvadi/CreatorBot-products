package bot_test

import (
	"context"
	"strings"
	"testing"
	"unicode"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/bot"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// speaking is a rig whose bot was started with BOT_LANG=env ("": none) and
// whose customers may choose.
func speaking(t *testing.T, env string) (*rig, *kitlang.Bot) {
	t.Helper()
	var speech *kitlang.Bot
	r := newRigWith(t, false, func(cfg *bot.Config, st *store.Store) {
		var err error
		if speech, err = botcopy.NewLang(context.Background(), st, kitlang.BotOptions{Env: env}); err != nil {
			t.Fatal(err)
		}
		features, err := switches.New(st, nil)
		if err != nil {
			t.Fatal(err)
		}
		cfg.Lang, cfg.Users, cfg.Features = speech, kitlang.PGUsers{Pool: st.Pool()}, features
	})
	return r, speech
}

// persian reports the first message that has a Persian letter, but for the
// names the owner typed and the name of the Persian language.
func persian(messages ...string) string {
	for _, m := range messages {
		rest := strings.NewReplacer("آلمان", "", "ماهانه", "", "فارسی", "").Replace(m)
		if strings.ContainsFunc(rest, func(c rune) bool { return unicode.Is(unicode.Arabic, c) }) {
			return m
		}
	}
	return ""
}

func buttonTexts(m *shown) []string {
	var out []string
	if m.kb != nil {
		for _, row := range m.kb.InlineKeyboard {
			for _, b := range row {
				out = append(out, b.Text)
			}
		}
	}
	return out
}

// everything the chat has seen, with its buttons.
func seen(r *rig, chat int64) []string {
	var out []string
	for _, m := range r.tg.to(chat) {
		out = append(out, m.text)
		out = append(out, buttonTexts(m)...)
	}
	return out
}

// With BOT_LANG=en a purchase reads in English from the first message to the
// last, values and buttons too.
func TestAnEnglishBotSellsInEnglish(t *testing.T) {
	r, _ := speaking(t, "en")
	r.panels[r.pid].Links = []string{vlessA}
	bought(t, r)
	if got := persian(seen(r, cust)...); got != "" {
		t.Fatal("Persian in an English bot:", got)
	}
	out := strings.Join(seen(r, cust), "\n")
	for _, want := range []string{"10 GB", "Days: 30", "Subscription link ("} {
		if !strings.Contains(out, want) {
			t.Fatalf("no %q in %s", want, out)
		}
	}
	r.say(cust, "/wallet")
	if got := r.tg.text(cust); !strings.Contains(got, "Toman") || persian(got) != "" {
		t.Fatal("the wallet:", got)
	}
}

// A bot without BOT_LANG is Persian and offers no language; a customer who may
// choose reads their own, and nobody else does.
func TestACustomerChoosesTheirLanguage(t *testing.T) {
	r, _ := speaking(t, "")
	r.say(cust, "/start")
	if got := strings.Join(buttonTexts(r.tg.last(cust)), " "); strings.Contains(got, "زبان") {
		t.Fatal("the language button is there while nobody may choose:", got)
	}
	if err := r.st.SetSetting(context.Background(), "feature."+kitlang.UserFeature, "1"); err != nil {
		t.Fatal(err)
	}
	r.say(cust, "/lang")
	r.press(cust, find(t, r.tg.last(cust), "lg:en"))
	if got := persian(r.tg.text(cust)); got != "" {
		t.Fatal("home after choosing English:", got)
	}
	r.say(other, "/start")
	if persian(r.tg.text(other)) == "" {
		t.Fatal("another customer's language changed:", r.tg.text(other))
	}
}

// What the owner wrote is Persian and stays: in an English bot the English
// default is shown, and back in Persian the owner's words are there again.
func TestOwnersWordsSurviveALanguageChange(t *testing.T) {
	r, speech := speaking(t, "")
	ctx := context.Background()
	if err := r.st.SetSetting(ctx, "welcome_text", "سلام از فروشگاه من"); err != nil {
		t.Fatal(err)
	}
	r.say(cust, "/start")
	if got := r.tg.text(cust); !strings.Contains(got, "سلام از فروشگاه من") {
		t.Fatal(got)
	}
	for code, want := range map[string]bool{"en": false, "fa": true} {
		if err := speech.Set(ctx, code); err != nil {
			t.Fatal(err)
		}
		r.say(cust, "/start")
		if got := r.tg.text(cust); strings.Contains(got, "سلام از فروشگاه من") != want {
			t.Fatal(code, got)
		}
	}
}

// A notice from a background job, and one to the admins, are written for the
// reader, not for whoever caused them.
func TestNoticesAreWrittenInTheReadersLanguage(t *testing.T) {
	r, _ := speaking(t, "")
	ctx := context.Background()
	if err := r.st.SetSetting(ctx, "feature."+kitlang.UserFeature, "1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.st.EnsureUser(ctx, cust, "u"); err != nil {
		t.Fatal(err)
	}
	users := kitlang.PGUsers{Pool: r.st.Pool()}
	if err := users.SetUserLang(ctx, cust, "en"); err != nil {
		t.Fatal(err)
	}
	// an admin's Persian context, as an approval would have it
	admin := kitlang.With(ctx, "fa")
	to := r.note.Speaking(admin, cust)
	r.note.Tell(to, cust, botcopy.Note{Key: "wallet.charged",
		Values: map[string]string{"amount": "1", "balance": "2"}})
	if got := persian(r.tg.text(cust)); got != "" {
		t.Fatal("the customer's notice:", got)
	}
	var written []string
	r.note.NotifyAdmins(kitlang.With(ctx, "en"), func(c context.Context) string {
		code, _ := kitlang.From(c)
		written = append(written, code)
		return "x"
	})
	if len(written) != 1 || written[0] != "fa" {
		t.Fatal("the admin was written in", written)
	}
}

// The last resort, an address by IP, is said as such; beside a link by domain
// the single configs are headed as extra ones.
func TestTheWordsOfTheLastResortAndOfTheExtraLinks(t *testing.T) {
	r := newRig(t)
	r.panels[r.pid].SubBase = ipSub
	r.panels[r.pid].Links = nil
	atBuy, _, v := bought(t, r)
	if !strings.Contains(atBuy, "الان فقط این لینک در دسترس است") || !strings.Contains(atBuy, v.SubURL) {
		t.Fatal(atBuy)
	}
	with := newRig(t)
	with.panels[with.pid].Links = []string{vlessA}
	atBuy, _, _ = bought(t, with)
	if !strings.Contains(atBuy, "لینک‌های تکی، اگر برنامه لینک اشتراک را نمی‌پذیرد") {
		t.Fatal(atBuy)
	}
}

// A service whose last delivery had nothing does not promise configs.
func TestTheCardPromisesNoConfigsAfterAnEmptyDelivery(t *testing.T) {
	r := newRig(t)
	r.panels[r.pid].SubBase = "/sub/"
	r.panels[r.pid].Links = nil
	_, _, v := bought(t, r)
	if got := card(r, v.ID); strings.Contains(got, "برای دیدن کانفیگ") {
		t.Fatal(got)
	}
}
