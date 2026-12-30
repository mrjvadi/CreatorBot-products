package jobs_test

import (
	"context"
	"slices"
	"testing"

	"github.com/mrjvadi/products/promo/internal/jobs"
)

type ran []jobs.Kind

func (r *ran) Run(_ context.Context, j jobs.Job) jobs.Outcome {
	*r = append(*r, j.Kind)
	return jobs.Outcome{}
}

func TestSwitchedOffNothingNewIsSentButWhatIsUpStillComesDown(t *testing.T) {
	var next ran
	var cancelled []int64
	g := jobs.Gate{Next: &next, Allowed: func(context.Context, jobs.Kind) bool { return false },
		Cancel: func(_ context.Context, ids []int64) error { cancelled = append(cancelled, ids...); return nil }}
	for _, k := range []jobs.Kind{jobs.Send, jobs.Reply, jobs.KeepLast, jobs.Buttons, jobs.Reminder, jobs.EndCycle, jobs.Delete} {
		g.Run(context.Background(), jobs.Job{Kind: k, Reservation: 4})
	}
	if !slices.Equal([]jobs.Kind(next), []jobs.Kind{jobs.EndCycle, jobs.Delete}) || !slices.Equal(cancelled, []int64{4}) {
		t.Fatal(next, cancelled)
	}
}
