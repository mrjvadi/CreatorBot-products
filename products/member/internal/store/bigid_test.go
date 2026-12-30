package store_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/testdb"
)

// Real channel ids (-100…) do not fit 32 bits; the chart of one chat must
// take them.
func TestSeriesTakesARealChannelID(t *testing.T) {
	const chat = int64(-1_001_234_567_890)
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	if err := s.Bump(ctx, t0, chat, store.KindJoined, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.Series(ctx, chat, 7, t0)
	if err != nil || len(got) != 1 || got[0].Joined != 1 {
		t.Fatalf("series: %+v, err %v", got, err)
	}
}
