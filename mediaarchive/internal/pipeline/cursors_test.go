package pipeline_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

func historyOf(n int) []map[string]any {
	var h []map[string]any
	for id := n; id >= 1; id-- {
		h = append(h, textMsg(id, "chatter"))
	}
	return h
}

func TestNewPostsAndOlderPostsAreTakenInOncePerPostAcrossARestart(t *testing.T) {
	e := newEnv(t)
	e.page = 3
	e.build()
	hist := historyOf(7)
	e.ag.On("read_messages", readsFrom("@src", hist))
	e.steps(1) // the first read: newest page 7,6,5
	src, _ := e.st.Source(context.Background(), e.src.ID)
	if src.Cursor != 7 || src.BackfillCursor != 5 {
		t.Fatalf("cursors %+v", src)
	}
	e.build() // restart in the middle of the walk back
	e.steps(1)
	src, _ = e.st.Source(context.Background(), e.src.ID)
	if src.Cursor != 7 || src.BackfillCursor != 2 {
		t.Fatalf("after restart %+v", src)
	}
	// two new posts arrive; the walk back finishes
	hist = append([]map[string]any{textMsg(9, "new"), textMsg(8, "new")}, hist...)
	e.ag.On("read_messages", readsFrom("@src", hist))
	e.steps(6)
	src, _ = e.st.Source(context.Background(), e.src.ID)
	if src.Cursor != 9 || !src.BackfillDone {
		t.Fatalf("%+v", src)
	}
	items, total, _ := e.st.Items(context.Background(), store.ItemFilter{SourceID: e.src.ID, Limit: 100})
	if total != 9 || len(items) != 9 {
		t.Fatalf("%d items, want one per post 1..9", total)
	}
}

func TestMoreNewPostsThanOnePageLeaveNoGap(t *testing.T) {
	e := newEnv(t)
	e.page = 3
	e.build()
	e.ag.On("read_messages", readsFrom("@src", historyOf(2)))
	e.steps(1)
	hist := historyOf(12) // ten posts arrived while nobody looked
	e.ag.On("read_messages", readsFrom("@src", hist))
	e.steps(1)
	for id := int64(1); id <= 12; id++ {
		e.item(id, 0) // fails the test when a post is missing
	}
}

func TestABackfillStopsAtTheOperatorsLimitAndCanBeSwitchedOff(t *testing.T) {
	e := newEnv(t)
	e.page = 4
	e.build()
	e.ag.On("read_messages", readsFrom("@src", historyOf(12)))
	if _, err := e.st.SetBackfill(context.Background(), e.src.ID, 6, false); err != nil {
		t.Fatal(err)
	}
	e.steps(8)
	src, _ := e.st.Source(context.Background(), e.src.ID)
	if !src.BackfillDone {
		t.Fatalf("%+v", src)
	}
	items, _, _ := e.st.Items(context.Background(), store.ItemFilter{SourceID: e.src.ID, Limit: 100})
	for _, it := range items {
		if it.PostID < 6 {
			t.Fatalf("post %d is older than the limit", it.PostID)
		}
	}
}
