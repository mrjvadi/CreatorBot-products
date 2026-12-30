package bot_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// menus records the command lists by "chat:language".
type menus struct {
	mu   sync.Mutex
	sets map[string][]string
}

func key(s tg.BotCommandScope, code string) string { return s.Type + ":" + code }

func (m *menus) SetMyCommandsLang(_ context.Context, s tg.BotCommandScope, code string, cmds []tg.BotCommand) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for _, c := range cmds {
		out = append(out, c.Command+" "+c.Description)
	}
	m.sets[key(s, code)] = out
	return nil
}

func (m *menus) DeleteMyCommandsLang(_ context.Context, s tg.BotCommandScope, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sets, key(s, code))
	return nil
}

func TestAnAdminChoosesALanguageOnlyWhileTheFeatureIsOn(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.b.Handle(ctx, msg(owner, "/start"))
	if hasButton(r.tg.last(), "زبان") != nil {
		t.Fatal("a language button while the feature is off")
	}
	if err := r.st.SetSetting(ctx, "feature.user_language", "1"); err != nil {
		t.Fatal(err)
	}
	r.b.Handle(ctx, msg(owner, "/start"))
	if hasButton(r.tg.last(), "🌍 زبان") == nil {
		t.Fatal(buttons(r.tg.last()))
	}
	r.b.Handle(ctx, press(owner, "lg"))
	if hasButton(r.tg.last(), "English") == nil {
		t.Fatal(buttons(r.tg.last()))
	}
	r.b.Handle(ctx, press(owner, "lg:en"))
	if s := r.tg.last(); !strings.Contains(s.text, "Member bot") || hasButton(s, "➕ Add to a channel") == nil {
		t.Fatal(s.text)
	}
	r.b.Handle(ctx, press(owner, "cs:0"))
	if !strings.Contains(r.tg.last().text, "Channels") {
		t.Fatal(r.tg.last().text)
	}
	// Someone else keeps the bot's language.
	r.b.Handle(ctx, msg(viewer, "/start"))
	if !strings.Contains(r.tg.last().text, "ربات ممبر") {
		t.Fatal(r.tg.last().text)
	}
}

func TestMenusFollowEachAdminsLanguage(t *testing.T) {
	m := &menus{sets: map[string][]string{}}
	r := setupWith(t, "", func(f *fakeTG) any {
		return struct {
			*fakeTG
			*menus
		}{f, m}
	})
	ctx := context.Background()
	if err := r.st.SetSetting(ctx, "feature.user_language", "1"); err != nil {
		t.Fatal(err)
	}
	r.b.Handle(ctx, press(owner, "lg:en"))
	if got := m.sets["chat:"]; !slices.Contains(got, "lang Change language") {
		t.Fatal(m.sets)
	}
	delete(m.sets, "chat:")
	r.b.SyncCommands(ctx)
	if got := m.sets["default:"]; !slices.Contains(got, "start منوی اصلی") {
		t.Fatal(m.sets)
	}
	if got := m.sets["default:en"]; !slices.Contains(got, "start Main menu") {
		t.Fatal(m.sets)
	}
	r.b.Handle(ctx, press(owner, "lg:fa"))
	if _, set := m.sets["chat:"]; set {
		t.Fatal("going back to the bot's language keeps the chat menu", m.sets)
	}
}
