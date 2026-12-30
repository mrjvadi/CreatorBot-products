package jobs

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// TimelineRow is a send that exists: planned, on display, or over.
type TimelineRow struct {
	At, End  time.Time
	State    string
	Campaign int32
	Banner   int32
	Chat     int64
}

// Names are the words the timeline shows for ids.
type Names struct {
	Campaign map[int32]string
	Banner   map[int32]string
	Chat     map[int64]string
}

// TimelineStore is what the timeline reads; *store.Store implements it.
type TimelineStore interface {
	TimelineRows(ctx context.Context, from, to time.Time) ([]TimelineRow, error)
	RunningPlans(ctx context.Context) ([]Plan, error)
	Names(ctx context.Context) (Names, error)
}

// Entry is one send on the timeline.
type Entry struct {
	At, End      time.Time
	State        string // planned, live, done, cut, failed, or "projected": not planned yet
	Campaign     int32
	CampaignName string
	Banner       int32
	BannerName   string
	Chat         int64
	ChatTitle    string
}

// Filter narrows a day; zero fields match everything.
type Filter struct {
	Campaign int32
	Chat     int64
}

// Projected is the state of a send that follows from the campaigns but is not
// planned yet.
const Projected = "projected"

// Timeline shows what the campaigns send on a day: what already happened or is
// planned from the stored sends, and the rest worked out from the campaigns
// by the same rules the planner uses.
type Timeline struct {
	st  TimelineStore
	rnd func(n int) int
	now func() time.Time
}

// NewTimeline builds a timeline; now may be nil.
func NewTimeline(st TimelineStore, rnd func(n int) int, now func() time.Time) *Timeline {
	if now == nil {
		now = time.Now
	}
	return &Timeline{st: st, rnd: rnd, now: now}
}

// Day lists the sends starting in [from, to), in time order.
func (t *Timeline) Day(ctx context.Context, from, to time.Time, f Filter) ([]Entry, error) {
	rows, err := t.st.TimelineRows(ctx, from, to)
	if err != nil {
		return nil, fmt.Errorf("reading the sends of a day: %w", err)
	}
	plans, err := t.st.RunningPlans(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the running campaigns: %w", err)
	}
	names, err := t.st.Names(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading names: %w", err)
	}
	var out []Entry
	for _, r := range rows {
		out = append(out, Entry{At: r.At, End: r.End, State: r.State, Campaign: r.Campaign, Banner: r.Banner, Chat: r.Chat})
	}
	out = append(out, t.project(plans, from, to)...)
	out = slices.DeleteFunc(out, func(e Entry) bool {
		return f.Campaign != 0 && e.Campaign != f.Campaign || f.Chat != 0 && e.Chat != f.Chat
	})
	for i := range out {
		out[i].CampaignName, out[i].BannerName, out[i].ChatTitle = names.Campaign[out[i].Campaign], names.Banner[out[i].Banner], names.Chat[out[i].Chat]
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return a.At.Compare(b.At) })
	return out, nil
}

// project works out the sends the running campaigns will make in [from, to)
// beyond what is planned already.
func (t *Timeline) project(plans []Plan, from, to time.Time) []Entry {
	start := later(from, t.now())
	if !start.Before(to) {
		return nil
	}
	var out []Entry
	for _, pl := range plans {
		for _, ch := range pl.Chats {
			for _, s := range banner.NextSlots(pl.Campaign, pl.Banners, ch.State, start, to.Sub(start), t.rnd) {
				if !s.At.Before(to) {
					break
				}
				out = append(out, Entry{At: s.At, End: s.Cycle.End, State: Projected, Campaign: pl.Campaign.ID, Banner: s.BannerID, Chat: ch.Chat})
			}
		}
	}
	return out
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
