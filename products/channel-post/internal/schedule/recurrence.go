// Package schedule computes recurrence next-runs and the missed-run policy
// (design §11.7/§11.8). Pure functions, fully unit-tested, timezone-aware.
package schedule

import (
	"fmt"
	"sort"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// NextRun returns the first run strictly after `after`, in UTC. Wall times
// are interpreted in the rule's timezone; a wall time inside a DST gap
// resolves to the first valid instant after the gap, and an ambiguous
// (fall-back) wall time resolves to its first occurrence.
func NextRun(rule domain.RecurrenceRule, after time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(rule.Timezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("schedule: timezone: %w", err)
	}
	if len(rule.Times) == 0 {
		return time.Time{}, fmt.Errorf("schedule: no times")
	}
	times := append([]string(nil), rule.Times...)
	sort.Strings(times)

	start := after.In(loc)
	// Search day by day; a monthly rule needs at most ~32 days, weekly 7.
	for d := 0; d < 400; d++ {
		day := time.Date(start.Year(), start.Month(), start.Day()+d, 0, 0, 0, 0, loc)
		if !dayMatches(rule, day) {
			continue
		}
		for _, ts := range times {
			var hh, mm int
			if _, err := fmt.Sscanf(ts, "%d:%d", &hh, &mm); err != nil || hh > 23 || mm > 59 {
				return time.Time{}, fmt.Errorf("schedule: bad time %q", ts)
			}
			cand := wallClock(loc, day.Year(), day.Month(), day.Day(), hh, mm)
			if cand.After(after) && !cand.Before(rule.StartAt) {
				if rule.EndAt != nil && cand.After(*rule.EndAt) {
					return time.Time{}, ErrEnded
				}
				return cand.UTC(), nil
			}
		}
	}
	return time.Time{}, ErrEnded
}

// ErrEnded means the rule has no future run (past its end date).
var ErrEnded = fmt.Errorf("schedule: recurrence ended")

func dayMatches(rule domain.RecurrenceRule, day time.Time) bool {
	switch rule.Freq {
	case "daily":
		return true
	case "weekly":
		for _, wd := range rule.Weekdays {
			if int(day.Weekday()) == wd {
				return true
			}
		}
		return len(rule.Weekdays) == 0
	case "monthly":
		return day.Day() == rule.MonthDay
	default:
		return false
	}
}

// wallClock builds the instant for a local wall time, correcting DST gaps:
// time.Date normalises a nonexistent time forward in Go, which is exactly
// the "first valid instant after the gap" policy; we verify and nudge.
func wallClock(loc *time.Location, y int, m time.Month, d, hh, mm int) time.Time {
	t := time.Date(y, m, d, hh, mm, 0, 0, loc)
	// If normalisation moved us to a different wall time that is still
	// before the requested one (gap), step forward minute by minute to
	// the first instant whose wall clock is >= requested.
	if t.Hour() < hh || (t.Hour() == hh && t.Minute() < mm) {
		for t.Hour() < hh || (t.Hour() == hh && t.Minute() < mm) {
			t = t.Add(time.Minute)
		}
	}
	return t
}

// MissedDecision is what to do with a one-off scheduled post whose time
// passed while the instance was offline.
type MissedDecision string

const (
	SendLate   MissedDecision = "send_late"
	MarkMissed MissedDecision = "mark_missed"
)

// DecideMissed applies the missed-run policy: default sends up to 6h late,
// then marks missed (design §11.8); owner can choose always/never.
func DecideMissed(policy string, scheduledAt, now time.Time) MissedDecision {
	late := now.Sub(scheduledAt)
	switch policy {
	case "always":
		return SendLate
	case "never":
		if late > time.Minute {
			return MarkMissed
		}
		return SendLate
	default: // send_late_6h
		if late > 6*time.Hour {
			return MarkMissed
		}
		return SendLate
	}
}
