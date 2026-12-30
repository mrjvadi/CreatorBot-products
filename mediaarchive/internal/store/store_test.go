package store_test

import (
	"context"
	"sort"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/pgstore/testdb"

	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/migrations"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	db := testdb.New(t, testdb.Spec{Product: "mediaarchive", EnvOwner: "MEDIAARCHIVE_TEST_OWNER_DSN",
		AppRole: "mediaarchive_app", FS: migrations.FS, ProbeTable: "sources"})
	st, err := store.Open(context.Background(), db.AppDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func seedItems(t *testing.T, st *store.Store, n int) (store.Source, []store.Item) {
	t.Helper()
	ctx := context.Background()
	src, err := st.SaveSource(ctx, 0, "@s", "acc", 10)
	if err != nil {
		t.Fatal(err)
	}
	var posts []store.Post
	for i := 1; i <= n; i++ {
		posts = append(posts, store.Post{ID: int64(i), State: store.StateReady, Step: "publish",
			File: &store.PostFile{Chat: "@s", MsgID: int64(i), Name: "f.mkv", Size: int64(i)}})
	}
	if err := st.IngestPage(ctx, src.ID, store.Page{Posts: posts, Cursor: int64(n)}); err != nil {
		t.Fatal(err)
	}
	items, _, err := st.Items(ctx, store.ItemFilter{SourceID: src.ID, Limit: 200})
	if err != nil {
		t.Fatal(err)
	}
	return src, items
}

func TestConcurrentPublishesTakeDistinctCursorsInTheOrderTheyBecomeVisible(t *testing.T) {
	st := open(t)
	_, items := seedItems(t, st, 24)
	var wg sync.WaitGroup
	for _, it := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			it.Kind, it.Title = "film", "T"
			if _, err := st.Publish(context.Background(), store.PublishArgs{Item: it, DedupeKey: "k", GroupChat: -1, NewIDs: []int{int(it.ID)}}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	as, more, err := st.Catalog(context.Background(), 0, 100)
	if err != nil || more || len(as) != 24 {
		t.Fatalf("%d %v %v", len(as), more, err)
	}
	cursors := make([]int64, len(as))
	for i, a := range as {
		cursors[i] = a.Cursor
	}
	if !sort.SliceIsSorted(cursors, func(i, j int) bool { return cursors[i] < cursors[j] }) {
		t.Fatal("not in cursor order")
	}
	for i := 1; i < len(cursors); i++ {
		if cursors[i] == cursors[i-1] {
			t.Fatal("two assets share a cursor")
		}
	}
}

func TestOnlyOneOfManyConcurrentFlightsMayGo(t *testing.T) {
	st := open(t)
	_, items := seedItems(t, st, 1)
	var go1, unc atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := st.BeginFlight(context.Background(), items[0].ID, "forward", time.Now())
			if err != nil {
				t.Error(err)
			}
			if f == store.FlightGo {
				go1.Add(1)
			} else {
				unc.Add(1)
			}
		}()
	}
	wg.Wait()
	if go1.Load() != 1 || unc.Load() != 11 {
		t.Fatalf("go=%d uncertain=%d", go1.Load(), unc.Load())
	}
}

func TestPostsOfOneSourceNeverReachAnotherSourcesWork(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	a, _ := seedItems(t, st, 3)
	b, err := st.SaveSource(ctx, 0, "@other", "acc", 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.NextItem(ctx, b.ID, time.Now().Add(time.Hour)); err == nil {
		t.Fatal("source B was handed source A's item")
	}
	items, total, _ := st.Items(ctx, store.ItemFilter{SourceID: b.ID})
	if total != 0 || len(items) != 0 {
		t.Fatalf("%d", total)
	}
	if _, err := st.NextItem(ctx, a.ID, time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
}

func TestTheSameHandleCannotBeAddedTwice(t *testing.T) {
	st := open(t)
	if _, err := st.SaveSource(context.Background(), 0, "@dup", "a", 5); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveSource(context.Background(), 0, "@dup", "b", 5); err == nil {
		t.Fatal("duplicate accepted")
	}
}

func TestIngestingAPostTwiceKeepsOneItemAndTheCursorNeverGoesBack(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	src, _ := seedItems(t, st, 2)
	if err := st.IngestPage(ctx, src.ID, store.Page{Posts: []store.Post{{ID: 1, State: store.StateQueued, Step: "metadata"}}, Cursor: 1}); err != nil {
		t.Fatal(err)
	}
	_, total, _ := st.Items(ctx, store.ItemFilter{SourceID: src.ID})
	got, _ := st.Source(ctx, src.ID)
	if total != 2 || got.Cursor != 2 {
		t.Fatalf("total=%d cursor=%d", total, got.Cursor)
	}
}
