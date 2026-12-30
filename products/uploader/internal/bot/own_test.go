package bot_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/texts"
)

// keep stores rows the way the texts page saves them.
func (r *rig) keep(t *testing.T, rows map[string]string) {
	t.Helper()
	for key, value := range rows {
		if _, err := r.st.Pool().Exec(context.Background(), `insert into bot_texts (key, value) values ($1, $2)`, key, value); err != nil {
			t.Fatal(err)
		}
	}
	r.bot.ForgetTexts()
}

func inlineRows(s sent) []string {
	var out []string
	if s.kb != nil {
		for _, row := range s.kb.InlineKeyboard {
			var one []string
			for _, b := range row {
				one = append(one, b.Text)
			}
			out = append(out, strings.Join(one, " | "))
		}
	}
	return out
}

// ownButtons puts a button that opens the help and one that says a message
// under the support message.
func ownButtons() map[string]string {
	return map[string]string{
		"~layout.support": `{"rows":[["~helpp","~news1"]],"off":[]}`,
		"~own.helpp":      `{"kind":"screen","screen":"help"}`, "~label.helpp": "راهنمای من",
		"~own.news1": `{"kind":"text"}`, "~label.news1": "خبر", "~text.news1": "پیام تازه",
	}
}

func TestOwnButtonsUnderAMessageFollowTheSwitches(t *testing.T) {
	r := setup(t)
	r.keep(t, ownButtons())
	r.press(user, "u:sp")
	if got := inlineRows(r.tg.last()); !slices.Equal(got, []string{"راهنمای من | خبر"}) {
		t.Fatalf("%q", got)
	}
	r.press(user, "cb:news1")
	if got := r.tg.last().text; got != "پیام تازه" {
		t.Fatalf("%q", got)
	}
	r.press(user, "cb:helpp")
	help := r.tg.last().text
	r.press(user, "u:h")
	if help != r.tg.last().text {
		t.Fatalf("not the help: %q", help)
	}

	r.set(t, map[string]string{"feature.help": "0"})
	r.press(user, "cb:helpp")
	if got := r.tg.last().text; got == help {
		t.Fatalf("a switched-off screen opened: %q", got)
	}
	r.set(t, map[string]string{"feature.own_buttons": "0"})
	r.press(user, "u:sp")
	if got := inlineRows(r.tg.last()); len(got) != 0 {
		t.Fatalf("switched off: %q", got)
	}
}

func TestOwnButtonsOnTheKeyboardUnderTheChatBox(t *testing.T) {
	r, mt := setupD(t)
	rows := ownButtons()
	delete(rows, "~layout.support")
	rows["~layout.welcome"] = `{"rows":[["menu.help.label","~helpp"],["~news1"]],"off":["menu.search.label","menu.support.label"]}`
	r.keep(t, rows)
	r.set(t, map[string]string{texts.KeyMenuOn: "1"})

	r.say(user, "/start")
	menu := mt.menus[len(mt.menus)-1].rows
	if len(menu) < 2 || !slices.Equal(menu[0], []string{"❓ راهنما", "راهنمای من"}) || !slices.Equal(menu[1], []string{"خبر"}) {
		t.Fatalf("%q", menu)
	}
	r.say(user, "❓ راهنما")
	help := r.tg.last().text
	r.say(user, "راهنمای من")
	if got := r.tg.last().text; got != help {
		t.Fatalf("not the help: %q", got)
	}
	r.say(user, "خبر")
	if got := r.tg.last().text; got != "پیام تازه" {
		t.Fatalf("%q", got)
	}
	r.set(t, map[string]string{"feature.help": "0"})
	r.say(user, "راهنمای من")
	if got := r.tg.last().text; got == help {
		t.Fatalf("a switched-off screen opened: %q", got)
	}
}

// While a flow waits for input, the words typed belong to it, even those of an
// own button.
func TestAnOwnLabelTypedIntoAPromptIsTheInput(t *testing.T) {
	r, _ := setupD(t)
	r.keep(t, map[string]string{"~own.news1": `{"kind":"text"}`, "~label.news1": "خبر", "~text.news1": "پیام تازه"})
	r.set(t, map[string]string{texts.KeyMenuOn: "1"})
	r.build(t, "secret1")
	r.say(owner, "/password secret1 خبر")
	r.say(user, "secret1")
	r.tg.reset()
	r.say(user, "خبر")
	if files := r.tg.files(); len(files) != 1 {
		t.Fatalf("the password was not taken: %v %q", files, r.tg.last().text)
	}
}

// What an owner renamed on the released version reads the same, and nothing
// moves until they arrange it.
func TestButtonsRenamedBeforeKeepTheirPlaceAndName(t *testing.T) {
	r, mt := setupD(t)
	r.keep(t, map[string]string{"menu.help.label": "کمک", "btn.cancel": "بی‌خیال"})
	r.set(t, map[string]string{texts.KeyMenuOn: "1"})
	r.say(user, "/start")
	menu := mt.menus[len(mt.menus)-1].rows
	want := [][]string{{"🔍 جستجو"}, {"کمک", "💬 پشتیبانی"}, {"🎬 مجموعه‌ها"}}
	if !slices.EqualFunc(menu, want, slices.Equal) {
		t.Fatalf("%q", menu)
	}
	r.say(user, "🔍 جستجو")
	if got := inlineRows(r.tg.last()); !slices.Equal(got, []string{"بی‌خیال"}) {
		t.Fatalf("%q", got)
	}
}

// Every screen a button may lead to answers its press.
func TestEveryOwnTargetOpens(t *testing.T) {
	r := setup(t)
	for _, screen := range []string{"welcome", "help", "support", "search", "upload", "wallet", "plans", "folders", "series_list", "referral"} {
		id := strings.ReplaceAll(screen, "_", "")
		r.keep(t, map[string]string{"~own." + id: `{"kind":"screen","screen":"` + screen + `"}`, "~label." + id: screen})
		if screen == "upload" {
			continue // only while users may upload
		}
		r.tg.reset()
		r.press(user, "cb:"+id)
		// With no payment service wallet and plans say so in a toast, as
		// their own buttons do.
		toasted := len(r.tg.answers) > 0 && r.tg.answers[len(r.tg.answers)-1].text != ""
		if r.tg.last().text == "" && !toasted {
			t.Errorf("%s: nothing was said", screen)
		}
	}
}

// A keyboard label has no press to show a toast on, so the toast is sent.
func TestAnOwnLabelAlwaysGetsAReply(t *testing.T) {
	r, _ := setupD(t)
	r.keep(t, map[string]string{"~own.w": `{"kind":"screen","screen":"wallet"}`, "~label.w": "پول من"})
	r.tg.reset()
	r.say(user, "پول من")
	if r.tg.last().text == "" {
		t.Fatal("nothing was said")
	}
}
