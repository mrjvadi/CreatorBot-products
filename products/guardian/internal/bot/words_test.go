package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/features"
)

func newWords(t *testing.T, st *store.Store, keys bottext.Keys) *botcopy.Copy {
	t.Helper()
	sw, err := features.New(texts.Features(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Wired as cmd/guardiand does it.
	c, err := botcopy.New(st.Pool(), st, botcopy.Options{Keys: keys,
		OwnButtons: func(ctx context.Context) bool { return sw.On(ctx, features.OwnButtonsKey) }})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// def is the default wording of key for a person with no name.
func (r *rig) def(key string) string {
	r.t.Helper()
	got, err := r.words.Render(context.Background(), key, r.words.Values(context.Background(), alice, nil))
	if err != nil || got.Custom {
		r.t.Fatal(key, got, err)
	}
	return got.HTML
}

// matches fails unless the keyboard sent has the declared buttons of screen, in
// order; sample rows of the declaration stand for what the bot adds itself.
func (r *rig) matches(screen string, kb *tg.InlineKeyboardMarkup) {
	r.t.Helper()
	var want, got []string
	for _, row := range botcopy.Registry().Screens {
		if row.ID != screen {
			continue
		}
		for _, line := range row.Rows {
			for _, b := range line {
				if !b.Data && b.Key != texts.KeyBtnJoinDef {
					want = append(want, r.words.Button(context.Background(), b.Key))
				}
			}
		}
	}
	for _, line := range kb.InlineKeyboard {
		for _, b := range line {
			if b.CallbackData != "" || screen == botcopy.ScreenReady {
				got = append(got, b.Text)
			}
		}
	}
	if strings.Join(want, "|") != strings.Join(got, "|") {
		r.t.Errorf("%s: declared %q, sent %q", screen, want, got)
	}
}

func TestTheKeyboardsAreTheDeclaredOnes(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Chan", "https://t.me/chan")
	r.start(alice, r.code.Code)
	r.matches(botcopy.ScreenJoin, r.tg.last().kb)

	r.tg.failing[-1001] = true
	r.start(alice+1, r.code.Code)
	r.matches(botcopy.ScreenCannotCheck, r.tg.last().kb)

	r.tg.failing[-1001] = false
	r.tg.members[[2]int64{-1001, alice + 2}] = "member"
	r.start(alice+2, r.code.Code)
	r.matches(botcopy.ScreenReady, r.tg.last().kb)

	r.setting(texts.KeyRobotOn, "1")
	r.start(alice+3, r.code.Code)
	r.matches(botcopy.ScreenRobot, r.tg.last().kb)
	if got := r.tg.last().kb.InlineKeyboard[0][0].CallbackData; got != "rb:"+r.code.Code {
		t.Fatal(got)
	}
	r.setting(texts.KeyRatePerMin, "1")
	r.start(alice+4, r.code.Code)
	r.start(alice+4, r.code.Code)
	r.matches(botcopy.ScreenRate, r.tg.last().kb)
}

// A name or a link title that looks like a placeholder or a service key stays
// what was typed.
func TestWhatAPersonOrALinkIsNamedIsNeverExpanded(t *testing.T) {
	r := setup(t)
	code, err := r.st.AddCode(context.Background(), r.up.ID, "x", "{balance} {{currency.btc}}", "")
	if err != nil {
		t.Fatal(err)
	}
	r.start(alice, code.Code)
	if got := r.tg.last().text; !strings.Contains(got, "{balance} {{currency.btc}}") {
		t.Fatal(got)
	}
	for _, name := range []string{"{balance}", "{{currency.btc}}", "{title}", "<b>x"} {
		r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{From: &tg.User{ID: alice, FirstName: name},
			Chat: tg.Chat{ID: alice, Type: "private"}, Text: "/help"}})
		r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{From: &tg.User{ID: alice + 9, FirstName: name},
			Chat: tg.Chat{ID: alice + 9, Type: "private"}, Text: "hello"}})
		got := strings.ReplaceAll(r.tg.last().text, "\u2060", "") // the guard against links
		if strings.Contains(got, "<b>x") || !strings.Contains(got, strings.ReplaceAll(name, "<b>x", "&lt;b&gt;x")) {
			t.Errorf("%q: %q", name, got)
		}
	}
}
