package postimport

import (
	"slices"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/grouping"
)

func TestARangeIsAtMostTwoHundredIDsInOrder(t *testing.T) {
	for name, c := range map[string]struct {
		first, last int64
		ok          bool
	}{
		"one post":        {5, 5, true},
		"two hundred ids": {1, 200, true},
		"two hundred one": {1, 201, false},
		"backwards":       {9, 8, false},
		"message id zero": {0, 3, false},
	} {
		if got := CheckRange(c.first, c.last) == nil; got != c.ok {
			t.Errorf("%s: accepted %v, want %v", name, got, c.ok)
		}
	}
}

func TestPostsOfOneAlbumStayTogether(t *testing.T) {
	item := func(id int64, album, class string, date int64) Post {
		return Post{ID: id, Outcome: OutcomeItem, Album: album, Class: class, Date: date}
	}
	posts := []Post{
		item(1, "a", "visual", 100), item(2, "a", "visual", 100),
		item(3, "", "visual", 200), item(4, "", "visual", 200),
		item(5, "", "document", 200), // another kind cannot share that album
		{ID: 6, Outcome: OutcomeSkipped},
		item(8, "", "document", 200), // not the next id
	}
	var got []int
	for _, a := range Albums(posts) {
		got = append(got, len(a))
	}
	if want := []int{2, 2, 1, 1}; !slices.Equal(got, want) {
		t.Fatalf("album sizes %v, want %v", got, want)
	}
}

func TestTheGroupingSettingTravelsInABackup(t *testing.T) {
	for _, key := range []string{grouping.SettingOn, grouping.SettingWindow} {
		if !backup.SettingTravels(key, "10") {
			t.Errorf("%s would be lost by a restore", key)
		}
	}
}
