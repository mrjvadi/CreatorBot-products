package bot_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/emojilib/emojitest"

	"github.com/mrjvadi/products/promo/internal/bot"
)

// Only an admin's message feeds the library.
func TestOnlyAnAdminsEmojiAreKept(t *testing.T) {
	r := setup(t, "")
	lib, kept := emojitest.Library(t)
	b, err := bot.New(r.tg, r.st, fakeMembers{}, fakeFleet{}, bot.Config{Username: "promo_bot", Emoji: lib}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	b.Handle(context.Background(), emojitest.Send(stranger, "11"))
	b.Handle(context.Background(), emojitest.Send(owner, "22"))
	emojitest.Kept(t, kept, "22", owner)
}
