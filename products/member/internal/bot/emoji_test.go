package bot_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/emojilib/emojitest"
	"github.com/mrjvadi/products/kit/features"
	kitlang "github.com/mrjvadi/products/kit/lang"

	"github.com/mrjvadi/products/member/internal/bot"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/settings"
)

// Only an admin's message feeds the library.
func TestOnlyAnAdminsEmojiAreKept(t *testing.T) {
	r := setup(t, "")
	lib, kept := emojitest.Library(t)
	sw, err := features.New(settings.Features(), r.st, nil)
	if err != nil {
		t.Fatal(err)
	}
	speech, err := botcopy.NewLang(context.Background(), r.st, kitlang.BotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	b, err := bot.New(r.tg, r.st, r.reg, r.ev, r.cache, bot.Config{Username: "m", Features: sw, Lang: speech, Emoji: lib}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Handle(context.Background(), emojitest.Send(stranger, "11"))
	b.Handle(context.Background(), emojitest.Send(owner, "22"))
	emojitest.Kept(t, kept, "22", owner)
}
