package banner_test

import (
	"math/rand"
	"slices"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/schedule"
	"github.com/mrjvadi/products/promo/internal/banner"
)

const allDays = 0x7f

// at is a Tehran moment on Saturday 2026-12-12.
func at(h, m int) time.Time { return time.Date(2026, 12, 12, h, m, 0, 0, schedule.Tehran()) }

func win(from, to int) []linkv1.Window {
	return []linkv1.Window{{Days: allDays, From: from * 60, To: to * 60}}
}

func min(n int) time.Duration { return time.Duration(n) * time.Minute }

func plain(id int32) banner.Banner { return banner.Banner{ID: id, Name: "b", Main: 1} }

func withReplies(id int32, mins ...int) banner.Banner {
	b := plain(id)
	for i, m := range mins {
		b.Replies = append(b.Replies, banner.Reply{Message: int64(10 + i), Duration: min(m)})
	}
	return b
}

func seeded() func(int) int { return rand.New(rand.NewSource(7)).Intn }

func slotsOf(c banner.Campaign, bs []banner.Banner, st banner.ChannelState, now time.Time, hours int) []banner.Slot {
	m := map[int32]banner.Banner{}
	for _, b := range bs {
		m[b.ID] = b
	}
	return banner.NextSlots(c, m, st, now, time.Duration(hours)*time.Hour, seeded())
}

func times(ss []banner.Slot) []time.Time {
	var out []time.Time
	for _, s := range ss {
		out = append(out, s.At)
	}
	return out
}

func TestSlotsFollowTheIntervalInsideTheWindow(t *testing.T) {
	c := banner.Campaign{ID: 1, Windows: win(8, 12), Interval: min(60), BannerIDs: []int32{1}}
	got := times(slotsOf(c, []banner.Banner{plain(1)}, banner.ChannelState{}, at(8, 0), 6))
	want := []time.Time{at(8, 0), at(9, 0), at(10, 0), at(11, 0)}
	if !slices.EqualFunc(got, want, time.Time.Equal) {
		t.Fatalf("got %v", got)
	}
}

func TestAMomentOutsideTheWindowWaitsForItToOpen(t *testing.T) {
	c := banner.Campaign{ID: 1, Windows: win(8, 12), Interval: min(60), BannerIDs: []int32{1}}
	got := times(slotsOf(c, []banner.Banner{plain(1)}, banner.ChannelState{}, at(6, 30), 2))
	if len(got) != 1 || !got[0].Equal(at(8, 0)) {
		t.Fatalf("got %v", got)
	}
	if got := slotsOf(c, []banner.Banner{plain(1)}, banner.ChannelState{}, at(6, 30), 1); len(got) != 0 {
		t.Fatal("planned beyond the horizon", got)
	}
}

func TestAWindowThatCrossesMidnightKeepsSlotsOnBothSides(t *testing.T) {
	c := banner.Campaign{ID: 1, Windows: win(22, 2), Interval: min(90), BannerIDs: []int32{1}}
	got := times(slotsOf(c, []banner.Banner{plain(1)}, banner.ChannelState{}, at(22, 0), 5))
	want := []time.Time{at(22, 0), at(23, 30), at(25, 0), at(26, 0).Add(-30 * time.Minute)}
	if len(got) < 3 || !got[1].Equal(want[1]) || !got[2].Equal(want[2]) {
		t.Fatalf("got %v", got)
	}
	for _, s := range got {
		if !schedule.Active(c.Windows, 0, 0, s) {
			t.Fatalf("a slot outside the window: %v", s)
		}
	}
}

func TestACycleIsCutAtTheEndOfTheWindowAndDeletes(t *testing.T) {
	c := banner.Campaign{ID: 1, Windows: win(22, 2), Interval: min(30), BannerIDs: []int32{1}}
	cy := banner.PlanCycle(c, withReplies(1, 120, 120), at(23, 0))
	if !cy.Cut || !cy.Delete || !cy.End.Equal(at(26, 0)) {
		t.Fatalf("got %+v", cy)
	}
	if cy.End.Sub(cy.Start) != 3*time.Hour {
		t.Fatal("the cut cycle is the three hours left of the window")
	}
	if len(cy.Steps) != 2 || !cy.Steps[1].At.Equal(at(25, 0)) {
		t.Fatalf("the second reply still fits before the cut: %+v", cy.Steps)
	}
	late := banner.PlanCycle(c, withReplies(1, 60, 60, 60), at(25, 30))
	if len(late.Steps) != 1 || late.Steps[0].Index != 0 || !late.End.Equal(at(26, 0)) {
		t.Fatalf("replies that start after the cut never happen: %+v", late)
	}
}

func TestEachReplyHasItsOwnDurationAndTheCycleEndsWithTheLast(t *testing.T) {
	c := banner.Campaign{ID: 1, Interval: min(60)}
	cy := banner.PlanCycle(c, withReplies(1, 10, 25, 5), at(9, 0))
	if cy.Cut || !cy.Delete || !cy.End.Equal(at(9, 40)) {
		t.Fatalf("%+v", cy)
	}
	want := []time.Time{at(9, 0), at(9, 10), at(9, 35)}
	for i, s := range cy.Steps {
		if s.Index != i || !s.At.Equal(want[i]) {
			t.Fatalf("step %d: %+v", i, s)
		}
	}
}

func TestDeleteAfterCapsTheCycle(t *testing.T) {
	c := banner.Campaign{ID: 1, Interval: min(60), DeleteAfter: min(20)}
	cy := banner.PlanCycle(c, withReplies(1, 15, 15), at(9, 0))
	if !cy.End.Equal(at(9, 20)) || len(cy.Steps) != 2 || !cy.Delete {
		t.Fatalf("%+v", cy)
	}
	one := banner.PlanCycle(c, plain(1), at(9, 0))
	if !one.End.Equal(at(9, 20)) || !one.Delete {
		t.Fatalf("a banner without replies is deleted after the cap: %+v", one)
	}
}

func TestABannerWithoutAnyCapJustStays(t *testing.T) {
	c := banner.Campaign{ID: 1, Interval: min(60)}
	cy := banner.PlanCycle(c, plain(1), at(9, 0))
	if cy.Delete || !cy.End.Equal(at(10, 0)) {
		t.Fatalf("%+v", cy)
	}
}

func TestACycleDoesNotOverlapTheNextOne(t *testing.T) {
	c := banner.Campaign{ID: 1, Interval: min(10), BannerIDs: []int32{1}}
	got := times(slotsOf(c, []banner.Banner{withReplies(1, 25)}, banner.ChannelState{}, at(9, 0), 1))
	if len(got) < 2 || got[1].Sub(got[0]) != min(25) {
		t.Fatalf("the next cycle waits for the end of the last: %v", got)
	}
}

func TestACampaignPastItsEndDatePlansNothingAndCutsAtIt(t *testing.T) {
	c := banner.Campaign{ID: 1, Interval: min(60), BannerIDs: []int32{1}, EndAt: at(10, 30)}
	got := times(slotsOf(c, []banner.Banner{plain(1)}, banner.ChannelState{}, at(9, 0), 6))
	if len(got) != 2 {
		t.Fatalf("got %v", got)
	}
	cy := banner.PlanCycle(c, plain(1), at(10, 0))
	if !cy.Delete || !cy.End.Equal(at(10, 30)) {
		t.Fatalf("%+v", cy)
	}
}

func TestPlanningTwiceGivesTheSameSlots(t *testing.T) {
	c := banner.Campaign{ID: 1, Windows: win(8, 23), Interval: min(45), Order: banner.Random, BannerIDs: []int32{1, 2, 3}}
	bs := []banner.Banner{plain(1), plain(2), plain(3)}
	a := slotsOf(c, bs, banner.ChannelState{}, at(9, 7), 6)
	b := slotsOf(c, bs, banner.ChannelState{}, at(9, 7), 6)
	if len(a) == 0 || !slices.EqualFunc(a, b, func(x, y banner.Slot) bool { return x.At.Equal(y.At) && x.BannerID == y.BannerID }) {
		t.Fatal("not repeatable")
	}
}

func TestRotationIndex(t *testing.T) {
	for name, c := range map[string]struct{ elapsed, rotation, n, want int }{
		"no rotation always first": {999, 0, 5, 0},
		"zero banners is safe":     {10, 5, 0, 0},
		"first slot":               {0, 30, 3, 0},
		"second slot":              {30, 30, 3, 1},
		"wraps around":             {90, 30, 3, 0},
		"partway through a slot":   {45, 30, 3, 1},
	} {
		if got := banner.RotationIndex(c.elapsed, c.rotation, c.n); got != c.want {
			t.Errorf("%s: got %d", name, got)
		}
	}
}

func TestRotationChangesTheBannerEveryRotationOfTheWindow(t *testing.T) {
	c := banner.Campaign{ID: 1, Windows: win(8, 23), Interval: min(10), Order: banner.Rotate, Rotation: min(30), BannerIDs: []int32{1, 2}}
	got := slotsOf(c, []banner.Banner{plain(1), plain(2)}, banner.ChannelState{}, at(8, 0), 2)
	var ids []int32
	for _, s := range got[:8] {
		ids = append(ids, s.BannerID)
	}
	if !slices.Equal(ids, []int32{1, 1, 1, 2, 2, 2, 1, 1}) {
		t.Fatal(ids)
	}
}

func TestRandomNeverRepeatsBeforeEveryBannerWasShown(t *testing.T) {
	ids := []int32{1, 2, 3, 4}
	rnd := rand.New(rand.NewSource(1)).Intn
	var hist []int32
	for round := 0; round < 25; round++ {
		seen := map[int32]bool{}
		for range ids {
			id := banner.PickRandom(ids, hist, rnd)
			if seen[id] {
				t.Fatalf("round %d repeated %d", round, id)
			}
			seen[id] = true
			hist = append(hist, id)
		}
	}
}

func TestRandomIgnoresABannerThatLeftTheCampaign(t *testing.T) {
	got := banner.PickRandom([]int32{1, 2}, []int32{9, 1}, func(n int) int { return 0 })
	if got != 2 {
		t.Fatal(got)
	}
}

func TestKeepLastOnlyWhenSomeoneElsePostedAfterTheBanner(t *testing.T) {
	live := banner.Live{LiveIDs: []int64{100, 101}, Posted: []int64{100, 101}, Banner: banner.Banner{KeepAsLast: true}}
	for name, c := range map[string]struct {
		post int64
		want bool
	}{
		"a newer post":       {105, true},
		"an older post":      {90, false},
		"the banner's own":   {101, false},
		"the very next post": {102, true},
	} {
		if got := live.NeedsRepost(c.post); got != c.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
	live.Banner.KeepAsLast = false
	if live.NeedsRepost(105) {
		t.Fatal("a banner that did not ask to stay last was reposted")
	}
	if banner.TriggersKeepLast(banner.Banner{KeepAsLast: true}) {
		t.Fatal("two keep-last banners would repost each other forever")
	}
}

func TestTargetsFollowTagsDownTheTreeAndTheMinimumMembers(t *testing.T) {
	tree := []banner.TagNode{{ID: 1}, {ID: 2, Parent: 1}, {ID: 3, Parent: 2}, {ID: 4}}
	chs := []banner.ChannelInfo{
		{ChatID: -1, OK: true, Members: 500, Tags: []int32{3}},
		{ChatID: -2, OK: true, Members: 50, Tags: []int32{2}},
		{ChatID: -3, OK: true, Members: 900, Tags: []int32{4}},
		{ChatID: -4, OK: false, Members: 900, Tags: []int32{1}},
		{ChatID: -5, OK: true, Members: 5, Tags: nil},
	}
	got := banner.Eligible(chs, tree, banner.Targets{Tags: []int32{1}, Chats: []int64{-5, -4}}, 100)
	if !slices.Equal(got, []int64{-1, -5}) {
		t.Fatal("a sub-tag counts, a small channel under a tag does not, a named one does, a lost one never:", got)
	}
}

func TestButtonsAreHttpsLinksWithinTheLimits(t *testing.T) {
	ok := [][]banner.Button{{{Text: "Go", URL: "https://t.me/x"}}}
	if err := banner.ValidateButtons(ok); err != nil {
		t.Fatal(err)
	}
	for name, rows := range map[string][][]banner.Button{
		"plain http":    {{{Text: "a", URL: "http://x.y"}}},
		"empty text":    {{{Text: " ", URL: "https://x.y"}}},
		"a space":       {{{Text: "a", URL: "https://x y"}}},
		"empty row":     {{}},
		"four in a row": {{{Text: "a", URL: "https://x.y"}, {Text: "a", URL: "https://x.y"}, {Text: "a", URL: "https://x.y"}, {Text: "a", URL: "https://x.y"}}},
	} {
		if banner.ValidateButtons(rows) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
