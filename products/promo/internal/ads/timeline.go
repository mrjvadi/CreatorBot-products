package ads

import (
	"sort"
	"time"

	"github.com/mrjvadi/products/kit/schedule"
)

// ShownAt reports whether a running ad's button is on at now: the same
// computation the connected bots make (kit/schedule).
func (a Ad) ShownAt(now time.Time) bool {
	return a.State == Active && schedule.Active(a.Windows, a.StartsMs, a.EndsMs, now)
}

// Change is the next moment an ad's button turns on or off.
type Change struct {
	AdID int32
	At   time.Time
	// On is true when the button turns on at At.
	On bool
}

// NextChanges lists, soonest first, the next on/off moment of every running
// ad, at most limit of them.
func NextChanges(list []Ad, now time.Time, limit int) []Change {
	out := []Change{}
	for _, a := range list {
		if a.State != Active {
			continue
		}
		at, ok := schedule.NextChange(a.Windows, a.StartsMs, a.EndsMs, now)
		if !ok {
			continue
		}
		out = append(out, Change{AdID: a.ID, At: at, On: !a.ShownAt(now)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
