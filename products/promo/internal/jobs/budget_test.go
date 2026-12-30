package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
)

// fakePlans is a PlanStore with running campaigns and no history.
type fakePlans struct {
	plans    []jobs.Plan
	reserved map[int32]int
	made     []jobs.NewReservation
}

func (f *fakePlans) ReminderLead(context.Context) (time.Duration, error) { return 0, nil }
func (f *fakePlans) EndExpiredCampaigns(context.Context, time.Time) ([]int32, error) {
	return nil, nil
}
func (f *fakePlans) RunningPlans(context.Context) ([]jobs.Plan, error) { return f.plans, nil }
func (f *fakePlans) Reserve(_ context.Context, r jobs.NewReservation) (bool, error) {
	f.reserved[r.Campaign]++
	f.made = append(f.made, r)
	return true, nil
}
func (f *fakePlans) OpenReservations(context.Context) ([]jobs.OpenReservation, error) {
	return nil, nil
}
func (f *fakePlans) CancelReservations(context.Context, []int64) error         { return nil }
func (f *fakePlans) CutReservations(context.Context, []int64, time.Time) error { return nil }

// repeatPlan is campaign id repeating a 20-reply banner (10 calls a minute per
// channel) in n channels.
func repeatPlan(id int32, n int) jobs.Plan {
	b := banner.Banner{ID: 1, Name: "b", Main: 1, ReplyMode: banner.Repeat, RepeatEvery: 4 * time.Minute}
	for i := range 20 {
		b.Replies = append(b.Replies, banner.Reply{Message: int64(10 + i), Duration: time.Minute})
	}
	p := jobs.Plan{Campaign: banner.Campaign{ID: id, Interval: time.Hour, BannerIDs: []int32{1}}, Banners: map[int32]banner.Banner{1: b}}
	for i := range n {
		p.Chats = append(p.Chats, jobs.ChatPlan{Chat: int64(-1000 - i)})
	}
	return p
}

func TestARunningCampaignWhoseRepeatsDoNotFitTheBudgetIsRefusedWithAReason(t *testing.T) {
	f := &fakePlans{reserved: map[int32]int{}, plans: []jobs.Plan{repeatPlan(2, 40), repeatPlan(1, 40)}}
	pl := jobs.NewPlanner(f, func(int) int { return 0 }, func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) }, nil)
	if err := pl.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.reserved[1] == 0 {
		t.Fatal("the older campaign keeps its place")
	}
	if f.reserved[2] != 0 {
		t.Fatal("the newer one is not planned at all, not planned halfway")
	}
	if why := pl.Refused.Why(2); why == "" || pl.Refused.Why(1) != "" {
		t.Fatalf("the reason must be said for the refused one only: %q / %q", why, pl.Refused.Why(1))
	}
}

func TestTheRefusalLiftsWhenTheLoadFitsAgain(t *testing.T) {
	f := &fakePlans{reserved: map[int32]int{}, plans: []jobs.Plan{repeatPlan(1, 40), repeatPlan(2, 40)}}
	pl := jobs.NewPlanner(f, func(int) int { return 0 }, func() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) }, nil)
	_ = pl.Tick(context.Background())
	f.plans = []jobs.Plan{repeatPlan(1, 40), repeatPlan(2, 5)}
	_ = pl.Tick(context.Background())
	if pl.Refused.Why(2) != "" || f.reserved[2] == 0 {
		t.Fatal("campaign 2 now fits and is planned")
	}
}

func TestARepeatPlansOnlyItsFirstStepAndTheEndKeepsTheMainPostWhenNothingDeletesIt(t *testing.T) {
	p := repeatPlan(1, 1)
	slot := banner.NextSlots(p.Campaign, p.Banners, banner.ChannelState{}, time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC), time.Minute, func(int) int { return 0 })[0]
	if len(slot.Cycle.Steps) < 10 {
		t.Fatal("the preview has every repeat:", len(slot.Cycle.Steps))
	}
	js := jobs.StepsOf(1, -1000, slot, 0)
	var replies int
	var end jobs.NewJob
	for _, j := range js {
		switch j.Kind {
		case jobs.Reply:
			replies++
			want := banner.RepeatAt(slot.At, -1000, 4*time.Minute, 0).Add(time.Second)
			if !j.RunAt.Equal(want) {
				t.Fatalf("the first repeat runs at its spread time: %v, want %v", j.RunAt, want)
			}
		case jobs.EndCycle:
			end = j
		}
	}
	if replies != 1 {
		t.Fatal("each repeat plans the next, not the queue:", replies)
	}
	if end.Arg != jobs.CloseReplies {
		t.Fatal("the last copy of the replies goes, the main post stays:", end.Arg)
	}
	if jobs.ReplyKey(1, -1000, slot.At, 0) == jobs.ReplyKey(1, -1000, slot.At, 1) {
		t.Fatal("one key per repeat")
	}
}
