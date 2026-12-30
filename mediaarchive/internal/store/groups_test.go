package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mrjvadi/mediaarchive/internal/parse"
	"github.com/mrjvadi/mediaarchive/internal/store"
)

type ep struct {
	title   string
	season  int
	episode int
	quality string
}

// reviewQueue puts one item per entry into review, filed under its title.
func reviewQueue(t *testing.T, st *store.Store, eps ...ep) []store.Item {
	t.Helper()
	_, items := seedItems(t, st, len(eps))
	for i := range items {
		e := eps[i]
		items[i].Kind, items[i].Title, items[i].Season, items[i].Episode, items[i].Quality = "series", e.title, e.season, e.episode, e.quality
		items[i].GroupKey = parse.GroupKey("series", e.title, 0)
		items[i].State, items[i].Step, items[i].Reason = store.StateReview, "metadata", "low_confidence"
		if err := st.Save(context.Background(), items[i]); err != nil {
			t.Fatal(err)
		}
	}
	return items
}

func TestTheReviewQueueHasOneEntryPerTitleWithItsEpisodesInOrder(t *testing.T) {
	st := open(t)
	reviewQueue(t, st, ep{"Dark", 2, 2, "720"}, ep{"Dark", 1, 1, "1080"}, ep{"Dark", 1, 1, "720"}, ep{"Lost", 1, 1, ""})
	gs, total, files, err := st.ReviewGroups(context.Background(), 10, 0)
	if err != nil || total != 2 || files != 4 || len(gs) != 2 {
		t.Fatalf("%v total=%d files=%d groups=%d", err, total, files, len(gs))
	}
	var dark store.ReviewGroup
	for _, g := range gs {
		if g.Title == "Dark" {
			dark = g
		}
	}
	got := ""
	for _, it := range dark.Items {
		got += it.Quality + "/" + string(rune('0'+it.Season)) + string(rune('0'+it.Episode)) + " "
	}
	if len(dark.Items) != 3 || got != "1080/11 720/11 720/22 " && got != "720/11 1080/11 720/22 " {
		t.Fatalf("order %q", got)
	}
}

func TestAGroupFixRenamesEveryItemKeepsEpisodeNumbersAndMergesEqualTitles(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	reviewQueue(t, st, ep{"دارک", 1, 1, "720"}, ep{"دارک", 1, 2, "720"}, ep{"Dark", 2, 1, "720"})
	key, merged, err := st.FixGroup(ctx, parse.GroupKey("series", "دارک", 0), store.GroupPatch{Title: "Dark"})
	if err != nil || !merged || key != "s|dark" {
		t.Fatalf("%q %v %v", key, merged, err)
	}
	g, err := st.ReviewGroup(ctx, key)
	if err != nil || len(g.Items) != 3 {
		t.Fatalf("%v %+v", err, g)
	}
	for _, it := range g.Items {
		if it.Title != "Dark" {
			t.Fatalf("not renamed: %+v", it)
		}
	}
	if g.Items[0].Season != 1 || g.Items[0].Episode != 1 || g.Items[2].Season != 2 {
		t.Fatalf("episode numbers changed: %+v", g.Items)
	}
}

func TestAGroupFixWhoseTitleNamesNothingChangesNothing(t *testing.T) {
	st := open(t)
	reviewQueue(t, st, ep{"Dark", 1, 1, ""})
	_, _, err := st.FixGroup(context.Background(), "s|dark", store.GroupPatch{Title: " 720p "})
	if !errors.Is(err, store.ErrNoTitle) {
		t.Fatalf("%v", err)
	}
	if _, err := st.ReviewGroup(context.Background(), "s|dark"); err != nil {
		t.Fatal(err)
	}
}

func TestApprovingChosenItemsLeavesTheRestAndAnotherGroupAndARepeatChangesNothing(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	items := reviewQueue(t, st, ep{"Dark", 1, 1, ""}, ep{"Dark", 1, 2, ""}, ep{"Dark", 1, 3, ""}, ep{"Lost", 1, 1, ""})
	n, err := st.DecideGroup(ctx, "s|dark", []int64{items[0].ID, items[1].ID, items[3].ID}, false, true)
	if err != nil || n != 2 {
		t.Fatalf("approved %d: %v (an item of another group must not count)", n, err)
	}
	if again, _ := st.DecideGroup(ctx, "s|dark", []int64{items[0].ID}, false, true); again != 0 {
		t.Fatalf("a repeat changed %d", again)
	}
	if got, _ := st.Item(ctx, items[0].ID); got.State != store.StateReady || got.Step != "publish" {
		t.Fatalf("%+v", got)
	}
	if got, _ := st.Item(ctx, items[3].ID); got.State != store.StateReview {
		t.Fatalf("another group's item moved: %+v", got)
	}
	n, err = st.DecideGroup(ctx, "s|dark", nil, true, false)
	if err != nil || n != 1 {
		t.Fatalf("rejected %d: %v", n, err)
	}
	if got, _ := st.Item(ctx, items[2].ID); got.State != store.StateRejected {
		t.Fatalf("%+v", got)
	}
}

func TestRowsFromBeforeGroupsExistedGetTheirKeysAndAppearInTheCatalogByTitle(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	_, items := seedItems(t, st, 3)
	for i, it := range items {
		it.Kind, it.Title, it.Season, it.Episode, it.Quality = "series", "The Dark", 1, i+1, "720"
		if err := st.Save(ctx, it); err != nil {
			t.Fatal(err)
		}
		if _, err := st.Publish(ctx, store.PublishArgs{Item: it, DedupeKey: "old", GroupChat: -1, NewIDs: []int{i + 1}}); err != nil {
			t.Fatal(err)
		}
	}
	if gs, _, _ := st.AssetGroups(ctx, "", "", 10, 0); len(gs) != 0 {
		t.Fatal("ungrouped rows are listed")
	}
	if err := st.BackfillGroups(ctx); err != nil {
		t.Fatal(err)
	}
	gs, total, err := st.AssetGroups(ctx, "dark", "published", 10, 0)
	if err != nil || total != 1 || len(gs) != 1 || len(gs[0].Assets) != 3 || gs[0].Key != "s|dark" {
		t.Fatalf("%v %d %+v", err, total, gs)
	}
	if held, _ := st.HasEpisode(ctx, "s|dark", 1, 2, "720"); !held {
		t.Fatal("a published episode is not held")
	}
	if held, _ := st.HasEpisode(ctx, "s|dark", 1, 2, "1080"); held {
		t.Fatal("another quality is held")
	}
}
