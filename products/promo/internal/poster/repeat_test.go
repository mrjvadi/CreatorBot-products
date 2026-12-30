package poster_test

import (
	"context"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
)

const tick = 10 * time.Second

// repeatMods makes a banner that repeats its replies every n minutes and stays
// for life minutes (0: the whole cycle).
func repeatMods(every, life int) func(*banner.Spec) {
	return func(s *banner.Spec) {
		s.ReplyMode, s.RepeatEvery = banner.Repeat, every
		if life > 0 {
			s.StayFullCycle, s.LifetimeMinutes = false, life
		}
	}
}

func (w *world) copies() int { return len(w.api.copied) }

func TestARepeatPostsTheReplySetEveryPeriodAndEachRepeatReplacesTheLast(t *testing.T) {
	w := newWorld(t)
	w.campaign(nil, w.banner("repeat", repeatMods(5, 20), 1, 1))
	w.advance(at(10, 1), tick)
	w.expectDisplay("the main post and the first set of replies", 1001, 1002, 1003)
	if w.api.copied[1].ReplyTo != 1001 || w.api.copied[2].ReplyTo != 1001 {
		t.Fatal("every reply of the set replies to the main post")
	}
	w.advance(at(10, 6), tick)
	w.expectDisplay("the second repeat replaced the first, it did not pile up", 1001, 1004, 1005)
	w.advance(at(10, 11), tick)
	w.expectDisplay("the third", 1001, 1006, 1007)
	w.advance(at(10, 16), tick)
	w.expectDisplay("the fourth and last", 1001, 1008, 1009)
	w.advance(at(10, 21), tick)
	w.expectDisplay("the banner's own 20 minutes are over: everything goes")
	if got := w.copies(); got != 9 {
		t.Fatal("one main post and four sets of two:", got)
	}
}

func TestARepeatThatRunsAgainAfterACrashPostsItsReplyOnce(t *testing.T) {
	w := newWorld(t)
	w.campaign(nil, w.banner("repeat", repeatMods(5, 20), 1))
	w.advance(at(10, 1), tick)
	w.expectDisplay("the first repeat is up", 1001, 1002)
	ctx := context.Background()
	id := w.reservations()[0].ID
	for _, key := range []string{"again", "and-again"} {
		if err := w.st.Enqueue(ctx, jobs.NewJob{Kind: jobs.Reply, Chat: chat, Reservation: id, Arg: 0, RunAt: w.now, Key: key}); err != nil {
			t.Fatal(err)
		}
	}
	w.advance(w.now.Add(time.Minute), tick)
	w.expectDisplay("a job for a repeat that already ran posts nothing", 1001, 1002)
	w.advance(at(10, 6), tick)
	w.expectDisplay("and the next repeat still came, once", 1001, 1003)
}

func TestARepeatSetsItsRepliesApartSoAChatKeepsItsOneSecondGap(t *testing.T) {
	w := newWorld(t)
	w.campaign(nil, w.banner("repeat", repeatMods(5, 20), 1, 1, 1))
	w.advance(at(10, 0).Add(25*time.Second), tick)
	w.expectDisplay("the first reply of the set is up, the rest wait their second", 1001, 1002)
	w.advance(at(10, 1), tick)
	w.expectDisplay("then the others", 1001, 1002, 1003, 1004)
}

func TestTheEndOfTheWindowDeletesTheLiveRepeats(t *testing.T) {
	w := newWorld(t)
	w.campaign(func(c *banner.CampaignSpec) {
		c.Windows = []linkv1.Window{{Days: 0x7f, From: 10 * 60, To: 10*60 + 12}}
	}, w.banner("repeat", repeatMods(5, 0), 1, 1))
	w.advance(at(10, 11), tick)
	w.expectDisplay("the third set is up inside the window", 1001, 1006, 1007)
	w.advance(at(10, 13), tick)
	w.expectDisplay("the window closed: no main post, no repeat stays")
	w.advance(at(11, 30), tick)
	w.expectDisplay("and nothing repeats after the cut")
	if got := w.copies(); got != 7 {
		t.Fatal("a main post and three sets of two, not one more:", got)
	}
}

func TestEachRepeatCopyIsDeletedAfterItsOwnMinutesWhateverThePeriod(t *testing.T) {
	w := newWorld(t)
	w.campaign(nil, w.banner("repeat", func(s *banner.Spec) {
		repeatMods(10, 25)(s)
		s.RepeatDelete = 3
	}, 1))
	w.advance(at(10, 1), tick)
	w.expectDisplay("the first copy is up", 1001, 1002)
	w.advance(at(10, 4).Add(30*time.Second), tick)
	w.expectDisplay("three minutes later it is gone, the banner stays", 1001)
	w.advance(at(10, 11), tick)
	w.expectDisplay("the next repeat brings it back", 1001, 1003)
	w.advance(at(10, 14).Add(30*time.Second), tick)
	w.expectDisplay("and takes it away again", 1001)
}

func TestARepeatingBannerWithNoEndLeavesTheMainPostButNotTheLastCopy(t *testing.T) {
	w := newWorld(t)
	w.campaign(func(c *banner.CampaignSpec) { c.IntervalMinutes = 120 }, w.banner("repeat", repeatMods(60, 0), 1))
	w.advance(at(11, 1), tick)
	w.expectDisplay("the second repeat replaced the first", 1001, 1003)
	w.advance(at(12, 1), tick)
	display := w.api.display()
	if len(display) != 3 || display[0] != 1001 {
		t.Fatal("the cycle's main post stays; its last copy is gone; the next cycle has its own pair:", display)
	}
}

func TestABannerWithItsOwnLifetimeIsDeletedBeforeTheCampaignsCycleEnds(t *testing.T) {
	w := newWorld(t)
	w.campaign(func(c *banner.CampaignSpec) { c.DeleteAfterMins = 30 }, w.banner("short", func(s *banner.Spec) {
		s.StayFullCycle, s.LifetimeMinutes = false, 10
	}))
	w.advance(at(10, 9), time.Minute)
	w.expectDisplay("still up inside its ten minutes", 1001)
	w.advance(at(10, 11), time.Minute)
	w.expectDisplay("deleted at ten minutes, not thirty")
	if got := w.state(1); got != jobs.Closed {
		t.Fatal("it ran its course:", got)
	}
}

func TestABannerThatStaysTheFullCycleLastsUntilTheCampaignsDeleteAfter(t *testing.T) {
	w := newWorld(t)
	w.campaign(func(c *banner.CampaignSpec) { c.DeleteAfterMins = 30 }, w.banner("full", nil))
	w.advance(at(10, 29), time.Minute)
	w.expectDisplay("up for the whole cycle", 1001)
	w.advance(at(10, 31), time.Minute)
	w.expectDisplay("and gone with it")
}
