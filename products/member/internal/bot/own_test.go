package bot_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/member/internal/bot"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

// A stranger sees the owner's buttons under the one line they get, and can
// press them although they run nothing.
func TestAStrangerUsesTheOwnersButtons(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, testdb.New(t).AppDSN, "inst_B")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	for key, value := range map[string]string{
		"~layout.stranger": `{"rows":[["~link1","~news1"]],"off":[]}`,
		"~own.link1":       `{"kind":"link","url":"https://t.me/our_news"}`, "~label.link1": "کانال ما",
		"~own.news1": `{"kind":"text"}`, "~label.news1": "خبر", "~text.news1": "پیام تازه",
	} {
		if _, err := st.Pool().Exec(ctx, `insert into bot_texts (key, value) values ($1, $2)`, key, value); err != nil {
			t.Fatal(err)
		}
	}
	sw, err := features.New(settings.Features(), st, nil)
	if err != nil {
		t.Fatal(err)
	}
	speech, err := botcopy.NewLang(ctx, st, kitlang.BotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	// Wired as cmd/memberd does it.
	words, err := botcopy.New(st.Pool(), botcopy.Options{
		OwnButtons: func(ctx context.Context) bool { return sw.On(ctx, features.OwnButtonsKey) }})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeTG{}
	b, err := bot.New(f, st, &fakeReg{}, &fakeEv{}, &fakeCache{}, bot.Config{Username: "my_member_bot", Words: words, Features: sw, Lang: speech},
		func() time.Time { return t0 }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	const stranger = int64(4242)
	b.Handle(ctx, msg(stranger, "سلام"))
	got := buttons(f.last())
	if len(got) != 2 || got[0].URL != "https://t.me/our_news" || got[1].CallbackData != "cb:news1" {
		t.Fatalf("%+v", got)
	}
	b.Handle(ctx, press(stranger, "cb:news1"))
	if s := f.last(); s.text != "پیام تازه" || s.chat != stranger {
		t.Fatalf("%+v", s)
	}
	if err := sw.Change(ctx, features.OwnButtonsKey, "0"); err != nil {
		t.Fatal(err)
	}
	b.Handle(ctx, msg(stranger, "سلام"))
	if got := buttons(f.last()); len(got) != 0 {
		t.Fatalf("switched off: %+v", got)
	}
}
