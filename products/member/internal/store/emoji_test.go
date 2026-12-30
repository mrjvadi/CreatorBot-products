package store_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/emojilib"

	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

func TestTheEmojiTableMatchesTheKit(t *testing.T) {
	st, err := store.Open(context.Background(), testdb.New(t).AppDSN, "inst_A")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	emojilib.AssertSchema(t, st.Pool())
}
