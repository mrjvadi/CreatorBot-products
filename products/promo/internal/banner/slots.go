package banner

import (
	"time"

	"github.com/mrjvadi/products/kit/schedule"
)

// ChannelState is what a channel already has: it fixes where the next slot
// can start and, for random order, what was shown.
type ChannelState struct {
	// NextFree is the earliest start of another cycle here (the last cycle's
	// start plus the interval, and not before it ended); zero when none ran.
	NextFree time.Time
	// History is the banners shown here, oldest first.
	History []int32
}

// Slot is one planned send.
type Slot struct {
	At       time.Time
	BannerID int32
	Cycle    Cycle
}

// maxSlots bounds one planning pass, whatever the interval.
const maxSlots = 64

// NextSlots lists the sends of campaign c in one channel that start in
// [now, now+horizon], in order. Slots follow the window: a moment outside it
// moves to the window's next opening, a cycle that would outlive the window is
// cut at its end, and a campaign past its end date plans nothing. Banners the
// campaign names but bs does not know (deleted) are skipped. rnd is only used
// for random order and is the caller's, so a test can seed it.
func NextSlots(c Campaign, bs map[int32]Banner, st ChannelState, now time.Time, horizon time.Duration, rnd func(n int) int) []Slot {
	var ids []int32
	for _, id := range c.BannerIDs {
		if _, ok := bs[id]; ok {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 || c.Interval <= 0 {
		return nil
	}
	hist := append([]int32(nil), st.History...)
	at := now.Truncate(time.Minute)
	if at.Before(now) {
		at = at.Add(time.Minute)
	}
	if st.NextFree.After(at) {
		at = st.NextFree
	}
	var out []Slot
	for len(out) < maxSlots {
		start, ok := opening(c, at)
		if !ok || start.After(now.Add(horizon)) {
			break
		}
		id := pickFor(c, ids, hist, start, rnd)
		cy := PlanCycle(c, bs[id], start)
		out = append(out, Slot{At: start, BannerID: id, Cycle: cy})
		hist = append(hist, id)
		at = cy.Next
	}
	return out
}

// opening is t if the window is open then, else the moment it opens next; false
// when the campaign is over by then or the window never opens again.
func opening(c Campaign, t time.Time) (time.Time, bool) {
	if !schedule.Active(c.Windows, 0, 0, t) {
		next, ok := schedule.NextChange(c.Windows, 0, 0, t)
		if !ok {
			return time.Time{}, false
		}
		t = next
	}
	if !c.EndAt.IsZero() && !t.Before(c.EndAt) {
		return time.Time{}, false
	}
	return t, true
}
