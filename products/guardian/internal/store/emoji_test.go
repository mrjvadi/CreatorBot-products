package store_test

import (
	"testing"

	"github.com/mrjvadi/products/kit/emojilib"

	"github.com/mrjvadi/products/guardian/internal/testdb"
)

func TestTheEmojiTableMatchesTheKit(t *testing.T) {
	emojilib.AssertSchema(t, open(t, testdb.New(t), "inst_A").Pool())
}
