package bot_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/emojilib/emojitest"

	"github.com/mrjvadi/products/guardian/internal/bot"
)

// Only an admin's message feeds the library.
func TestOnlyAnAdminsEmojiAreKept(t *testing.T) {
	r := setup(t)
	lib, kept := emojitest.Library(t)
	b, err := bot.New(r.tg, r.st, bot.Config{Username: "g", Box: r.box, Limiter: &bot.MemoryLimiter{}, Words: r.words, Emoji: lib}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Handle(context.Background(), emojitest.Send(555, "11"))
	b.Handle(context.Background(), emojitest.Send(owner, "22"))
	emojitest.Kept(t, kept, "22", owner)
}
