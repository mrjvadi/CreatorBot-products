package jobs

import "context"

// Gate runs a job only while its kind is allowed. A send that is not allowed
// is cancelled, so it does not wait for ever; other kinds are simply done.
// Taking messages down (EndCycle, Delete) is never refused: what the bot put
// in a channel leaves on time.
type Gate struct {
	Next    Steps
	Allowed func(ctx context.Context, k Kind) bool
	Cancel  func(ctx context.Context, reservations []int64) error
}

// Run implements Steps.
func (g Gate) Run(ctx context.Context, j Job) Outcome {
	if j.Kind == EndCycle || j.Kind == Delete || g.Allowed(ctx, j.Kind) {
		return g.Next.Run(ctx, j)
	}
	if j.Kind == Send {
		if err := g.Cancel(ctx, []int64{j.Reservation}); err != nil {
			return Outcome{Action: Transient, Err: err}
		}
	}
	return Outcome{}
}
