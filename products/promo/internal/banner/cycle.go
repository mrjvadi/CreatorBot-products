package banner

import (
	"time"

	"github.com/mrjvadi/products/kit/schedule"
)

// PlanCycle times one send of b that starts at start. The main post stays for
// the whole cycle, or for the banner's own Lifetime when that is set; replies
// come one after another (each for its own duration) or, in repeat mode, the
// reply set is posted again every period. The cycle closes when the last reply
// has had its time, the lifetime is over or DeleteAfter says so; the end of the
// window and the campaign's end date stop it too, which always deletes (a
// banner never stays past the hours it was given). A banner with nothing that
// ends it stays until the next cycle; the next cycle then follows one interval
// later.
func PlanCycle(c Campaign, b Banner, start time.Time) Cycle {
	cy := Cycle{Start: start, Next: start.Add(c.Interval)}
	if natural := naturalLength(c, b); natural > 0 {
		cy.End, cy.Delete = start.Add(natural), true
		cy.Next = later(cy.Next, cy.End)
	}
	if stop, ok := hardStop(c, start); ok && (cy.End.IsZero() || stop.Before(cy.End)) {
		cy.Cut = !cy.End.IsZero()
		cy.End, cy.Delete = stop, true
		if cy.Cut {
			cy.Next = later(cy.Next, stop)
		}
	}
	if cy.End.IsZero() {
		cy.End = start.Add(c.Interval)
	}
	if b.IsRepeat() {
		cy.Repeat, cy.Every = true, EffectiveEvery(b)
		cy.Steps = repeatSteps(cy.Every, start, cy.End)
		return cy
	}
	cy.Steps = replySteps(b.Replies, start, cy.End)
	return cy
}

// naturalLength is how long the banner itself would stay, 0 when nothing ends
// it: its own lifetime if it has one, else the sum of its replies' minutes
// (sequential mode); DeleteAfter caps either.
func naturalLength(c Campaign, b Banner) time.Duration {
	var natural time.Duration
	switch {
	case b.Lifetime > 0:
		natural = b.Lifetime
	case b.ReplyMode != Repeat:
		for _, r := range b.Replies {
			natural += r.Duration
		}
	}
	if c.DeleteAfter > 0 && (natural == 0 || c.DeleteAfter < natural) {
		natural = c.DeleteAfter
	}
	return natural
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// hardStop is the first moment a cycle starting at start must not outlive:
// the end of the window it started in, or the campaign's end date.
func hardStop(c Campaign, start time.Time) (time.Time, bool) {
	stop, ok := schedule.NextChange(c.Windows, 0, 0, start)
	if !c.EndAt.IsZero() && (!ok || c.EndAt.Before(stop)) {
		return c.EndAt, true
	}
	return stop, ok
}

func replySteps(rs []Reply, start, end time.Time) []Step {
	var out []Step
	at := start
	for i, r := range rs {
		if !at.Before(end) {
			break
		}
		out = append(out, Step{Index: i, At: at})
		at = at.Add(r.Duration)
	}
	return out
}
