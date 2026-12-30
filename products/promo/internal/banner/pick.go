package banner

import (
	"slices"
	"time"

	"github.com/mrjvadi/products/kit/schedule"
)

// RotationIndex says which of n banners a window shows after elapsed minutes
// when the banner changes every rotation minutes. No rotation, or nothing to
// rotate, is always the first.
func RotationIndex(elapsedMinutes, rotationMinutes, n int) int {
	if n <= 0 || rotationMinutes <= 0 {
		return 0
	}
	idx := (elapsedMinutes / rotationMinutes) % n
	if idx < 0 {
		idx += n
	}
	return idx
}

// PickRandom chooses one of ids at random, never one already shown in the
// current round. history is what was shown here, oldest first; a round ends
// when every id has been shown once, and then the next one starts empty.
// rnd(n) returns a number in [0, n). ids must not be empty.
func PickRandom(ids, history []int32, rnd func(n int) int) int32 {
	shown := map[int32]bool{}
	for _, h := range history {
		if !slices.Contains(ids, h) {
			continue // a banner that left the campaign does not count
		}
		shown[h] = true
		if len(shown) == len(ids) {
			shown = map[int32]bool{}
		}
	}
	var left []int32
	for _, id := range ids {
		if !shown[id] {
			left = append(left, id)
		}
	}
	return left[rnd(len(left))]
}

// pickFor chooses the banner of the slot at t.
func pickFor(c Campaign, ids, history []int32, t time.Time, rnd func(n int) int) int32 {
	if c.Order == Random {
		return PickRandom(ids, history, rnd)
	}
	start, ok := schedule.WindowStart(c.Windows, t)
	if !ok {
		start = t
	}
	return ids[RotationIndex(int(t.Sub(start)/time.Minute), int(c.Rotation/time.Minute), len(ids))]
}
