package bot_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/broadcast"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// previousRun leaves the broadcast as a run that sent to the first n people and
// then stopped would.
func previousRun(t *testing.T, st *store.Store, id int64, n int) {
	t.Helper()
	ctx, q := context.Background(), st.Queue()
	if _, ok, err := q.Running(ctx); !ok || err != nil {
		t.Fatalf("start: %v %v", ok, err)
	}
	for range n {
		user, ok, err := q.Claim(ctx, id)
		if !ok || err != nil {
			t.Fatalf("claim: %v %v", ok, err)
		}
		if err := q.Settle(ctx, id, user, broadcast.Sent); err != nil {
			t.Fatal(err)
		}
	}
}

// audience is everyone a broadcast started now would reach.
func audience(t *testing.T, st *store.Store) []int64 {
	t.Helper()
	ctx, q := context.Background(), st.Queue()
	b, err := st.CreateBroadcast(ctx, store.Broadcast{Text: "who", CreatedBy: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := q.Running(ctx); !ok || err != nil {
		t.Fatalf("start: %v %v", ok, err)
	}
	var out []int64
	for {
		user, ok, err := q.Claim(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		out = append(out, user)
	}
	if err := st.CancelBroadcast(ctx, b.ID); err != nil {
		t.Fatal(err)
	}
	return out
}
