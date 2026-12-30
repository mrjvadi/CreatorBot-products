// Package jobs is the banner engine's clock: a queue of small steps (send a
// banner, show a reply, close a cycle, remind, repost, add buttons) that a
// planner fills ahead of time and an executor works off while keeping to
// Telegram's limits. The queue lives in Postgres (internal/store implements
// Queue); nothing in here talks to a database or to Telegram directly.
package jobs

import (
	"context"
	"time"
)

// Kind is what a job does.
type Kind string

// The kinds of job.
const (
	Send     Kind = "send"      // post the main message of a banner
	Reply    Kind = "reply"     // show reply number Arg (repeat number Arg for a banner that repeats its replies)
	Delete   Kind = "delete"    // delete message Arg
	Reminder Kind = "reminder"  // tell the admins a send is coming
	KeepLast Kind = "keep_last" // repost a banner after post Arg by someone else
	EndCycle Kind = "end_cycle" // close a cycle; Arg is an EndMode
	Buttons  Kind = "buttons"   // add the channel's buttons under post Arg
)

// EndMode is how an end_cycle job closes a reservation.
const (
	CloseOnly int64 = 0 // the messages stay
	CloseDel  int64 = 1 // the cycle ran its course: delete what is live
	CloseCut  int64 = 2 // brought forward by a window end, a pause or an end: delete what is live
	// CloseReplies ends a repeating banner that has no end of its own: the last
	// copy of the replies goes, the main post stays.
	CloseReplies int64 = 3
)

// Job is one claimed step.
type Job struct {
	ID          int64
	Kind        Kind
	Chat        int64
	Reservation int64 // 0 for a job that belongs to no cycle
	Arg         int64
	RunAt       time.Time
	Attempts    int // including this run
}

// NewJob is a step to add to the queue. Key makes adding it twice add it once.
type NewJob struct {
	Kind        Kind
	Chat        int64
	Reservation int64
	Arg         int64
	RunAt       time.Time
	Key         string
}

// Queue is the Postgres job queue; *store.Store implements it. Every method
// is safe to call from several workers at once.
type Queue interface {
	// Claim takes up to n jobs due at now, pending or with an expired lease,
	// and leases them for lease. A job is never handed to two workers.
	Claim(ctx context.Context, now time.Time, lease time.Duration, n int) ([]Job, error)
	// Complete marks a claimed job done.
	Complete(ctx context.Context, id int64) error
	// Retry puts a claimed job back to run at at, remembering why.
	Retry(ctx context.Context, id int64, at time.Time, why string) error
	// Defer puts a claimed job back to run at at without counting the run as
	// an attempt: it did not fail, it was not its turn.
	Defer(ctx context.Context, id int64, at time.Time) error
	// Fail ends a job for good, remembering why.
	Fail(ctx context.Context, id int64, why string) error
}
