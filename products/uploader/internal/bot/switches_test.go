package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

const offAnswer = "خاموش"

// flip changes one switch the way the panel does, and puts it back after.
func flip(t *testing.T, r *rig, key, value string) {
	t.Helper()
	sw, err := switches.New(r.st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if err := sw.Change(context.Background(), key, value); err != nil {
		t.Fatal(key, err)
	}
	t.Cleanup(func() { _ = sw.Change(context.Background(), key, "") })
}

// Every command and button of every switch answers "switched off" while it is.
func TestASwitchedOffCommandOrButtonAnswersThatItIsOff(t *testing.T) {
	// Answered where they act, see gatedElsewhere and the tests below.
	elsewhere := map[string]bool{switches.Bot: true, switches.Welcome: true, switches.Help: true, switches.Referral: true}
	r := setup(t)
	for _, f := range switches.Catalogue {
		if elsewhere[f.Key] {
			continue
		}
		flip(t, r, f.Key, features.ValueOff)
		for _, s := range switches.List(switches.Surfaces[f.Key]) {
			kind, name, _ := strings.Cut(s, ":")
			r.tg.reset()
			switch kind {
			case "command":
				r.say(owner, "/"+name+" x")
				if got := r.tg.last().text; !strings.Contains(got, offAnswer) {
					t.Errorf("%s off, /%s: %q", f.Key, name, got)
				}
			case "callback":
				r.tg.mu.Lock()
				r.tg.answers = nil
				r.tg.mu.Unlock()
				r.press(owner, name+":x")
				r.tg.mu.Lock()
				got := r.tg.answers
				r.tg.mu.Unlock()
				if len(got) != 1 || !strings.Contains(got[0].text, offAnswer) {
					t.Errorf("%s off, press %s: %+v", f.Key, name, got)
				}
			}
		}
		flip(t, r, f.Key, "")
	}
}

func TestWithTheForcedJoinOffNobodyIsAskedToJoin(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/gl add @mychannel")
	flip(t, r, switches.Lock, features.ValueOff)
	r.tg.reset()
	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("still locked: %q", r.tg.last().text)
	}
	flip(t, r, switches.Lock, features.ValueOn)
	r.tg.reset()
	r.say(user, "abc")
	if len(r.tg.files()) != 0 {
		t.Fatal("the lock did not come back with its switch")
	}
}

func TestPausingTheBotIsTheSameSettingAsBefore(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	// A bot paused before there were switches stays paused.
	if err := r.st.SetSetting(context.Background(), switches.SettingPaused, "1"); err != nil {
		t.Fatal(err)
	}
	if switches.On(context.Background(), r.st, nil, switches.Bot) {
		t.Fatal("a paused bot reads as running")
	}
	r.say(user, "abc")
	if len(r.tg.files()) != 0 {
		t.Fatal("a paused bot delivered")
	}
	flip(t, r, switches.Bot, features.ValueOn)
	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("switched on: %q", r.tg.last().text)
	}
}

func TestWelcomeAndHelpSwitches(t *testing.T) {
	r := setup(t)
	flip(t, r, switches.Welcome, features.ValueOff)
	flip(t, r, switches.Help, features.ValueOff)
	for _, cmd := range []string{"/start", "/help"} {
		r.tg.reset()
		r.say(user, cmd)
		if got := r.tg.last().text; !strings.Contains(got, offAnswer) {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestSearchOffAnswersTheSearchCommand(t *testing.T) {
	r := setup(t)
	flip(t, r, switches.Search, features.ValueOff)
	r.say(user, "/search abc")
	if got := r.tg.last().text; !strings.Contains(got, offAnswer) {
		t.Fatalf("%q", got)
	}
}
