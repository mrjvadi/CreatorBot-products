package store_test

import (
	"testing"

	"github.com/mrjvadi/products/kit/emojilib"
)

func TestTheEmojiTableMatchesTheKit(t *testing.T) {
	emojilib.AssertSchema(t, open(t, "inst_A").Pool())
}
