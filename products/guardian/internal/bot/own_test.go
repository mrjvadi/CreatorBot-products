package bot_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/guardian/internal/texts"
)

// keep stores rows the way the texts page saves them.
func (r *rig) keep(rows map[string]string) {
	r.t.Helper()
	for key, value := range rows {
		if _, err := r.st.Pool().Exec(context.Background(), `insert into bot_texts (key, value) values ($1, $2)`, key, value); err != nil {
			r.t.Fatal(err)
		}
	}
	r.words.Forget()
}

func (r *rig) labels() []string {
	var out []string
	if kb := r.tg.last().kb; kb != nil {
		for _, row := range kb.InlineKeyboard {
			var one []string
			for _, b := range row {
				one = append(one, b.Text)
			}
			out = append(out, strings.Join(one, " | "))
		}
	}
	return out
}

func ownRows() map[string]string {
	return map[string]string{
		"~layout.welcome": `{"rows":[["~helpp","~news1"]],"off":["btn.language"]}`,
		"~own.helpp":      `{"kind":"screen","screen":"help"}`, "~label.helpp": "راهنما",
		"~own.news1": `{"kind":"text"}`, "~label.news1": "خبر", "~text.news1": "پیام تازه",
	}
}

func TestOwnButtonsOpenTheirScreenAndSayTheirMessage(t *testing.T) {
	r := setup(t)
	r.keep(ownRows())
	r.say(alice, "/start")
	if got := r.labels(); !slices.Equal(got, []string{"راهنما | خبر"}) || !slices.Equal(r.presses(), []string{"cb:helpp", "cb:news1"}) {
		t.Fatalf("%q %q", got, r.presses())
	}
	r.press(alice, "cb:helpp")
	if r.tg.last().text != r.def(texts.KeyHelp) {
		t.Fatalf("not the help: %q", r.tg.last().text)
	}
	r.press(alice, "cb:news1")
	if r.tg.last().text != "پیام تازه" {
		t.Fatalf("%q", r.tg.last().text)
	}
}

// An own button obeys what the command it stands for obeys.
func TestOwnButtonsObeyTheSwitches(t *testing.T) {
	r := setup(t)
	r.keep(ownRows())
	r.off("help")
	r.press(alice, "cb:helpp")
	if r.tg.last().text != r.def(texts.KeyFeatureOff) {
		t.Fatalf("%q", r.tg.last().text)
	}
	r.off("bot")
	r.press(alice, "cb:news1")
	if !r.lastSays("متوقف") {
		t.Fatalf("paused: %q", r.tg.last().text)
	}
	r.setting("feature.bot", "1")
	r.off("own_buttons")
	r.say(alice, "/start")
	if got := r.labels(); len(got) != 0 {
		t.Fatalf("switched off: %q", got)
	}
}

func TestAnArrangedWallKeepsTheChannelsAndTheRecheck(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Main channel", "https://t.me/mainchan")
	r.lock(-1002, "Second", "https://t.me/second")
	r.keep(map[string]string{"~layout.join": `{"rows":[["btn.joined"],["btn.join_default"]],"off":[]}`})
	r.start(alice, r.code.Code)
	want := []string{"ck:" + r.code.Code, "", ""}
	if got := r.presses(); !slices.Equal(got, want) {
		t.Fatalf("%q %q", got, r.labels())
	}
}

// Words an owner saved on the released version look the same.
func TestButtonsRenamedBeforeLookTheSame(t *testing.T) {
	r := setup(t)
	r.setting("btn.get", "بگیر")
	r.keep(map[string]string{"btn.language": "زبان من"})
	r.start(alice, r.code.Code)
	if got := r.labels(); !slices.Equal(got, []string{"بگیر"}) {
		t.Fatalf("%q", got)
	}
}
