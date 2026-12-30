package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// Action is what a step's result asks the executor to do with the job.
type Action int

// The actions.
const (
	Done      Action = iota // finished (or nothing left to do)
	Wait                    // not its turn: run again After later, no attempt used
	Transient               // failed, may work later: back off and count the attempt
	Rate                    // Telegram said slow down: every call waits After
	Permanent               // failed for good
	Lost                    // the bot lost its rights in the channel
)

// Outcome is the result of one step.
type Outcome struct {
	Action Action
	After  time.Duration
	Err    error
}

// Steps performs a job; internal/poster implements it.
type Steps interface {
	Run(ctx context.Context, j Job) Outcome
}

// Health is told when a channel cannot be served any more.
type Health interface {
	// Lost re-examines the channel (and tells the people who run the bot,
	// once) and stops its pending work.
	Lost(ctx context.Context, chat int64, err error)
}

// Config tunes an executor.
type Config struct {
	Batch       int           // jobs claimed per pass
	Lease       time.Duration // how long a claimed job is held
	MaxAttempts int           // a job that failed this many times is given up
	StepTimeout time.Duration
}

// DefaultConfig suits one bot.
func DefaultConfig() Config {
	return Config{Batch: 10, Lease: 2 * time.Minute, MaxAttempts: 8, StepTimeout: 30 * time.Second}
}

// Backoff is how long a job that failed attempt times waits: 30 s, doubling,
// at most 15 minutes.
func Backoff(attempt int) time.Duration {
	d := 30 * time.Second
	for i := 1; i < attempt && d < 15*time.Minute; i++ {
		d *= 2
	}
	return min(d, 15*time.Minute)
}

// Executor works the queue off.
type Executor struct {
	q      Queue
	steps  Steps
	lim    *Limiter
	health Health
	cfg    Config
	now    func() time.Time
	log    *slog.Logger
}

// NewExecutor wires an executor. now and log may be nil.
func NewExecutor(q Queue, s Steps, lim *Limiter, h Health, cfg Config, now func() time.Time, log *slog.Logger) *Executor {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	return &Executor{q: q, steps: s, lim: lim, health: h, cfg: cfg, now: now, log: log}
}

// Tick claims what is due and runs it once; it returns how many jobs it
// claimed, so a caller can go on at once while the queue is full.
func (e *Executor) Tick(ctx context.Context) (int, error) {
	js, err := e.q.Claim(ctx, e.now(), e.cfg.Lease, e.cfg.Batch)
	if err != nil {
		return 0, fmt.Errorf("claiming jobs: %w", err)
	}
	for _, j := range js {
		if ctx.Err() != nil {
			return len(js), ctx.Err() // the lease runs out and another pass takes it
		}
		e.handle(ctx, j)
	}
	return len(js), nil
}

func (e *Executor) handle(ctx context.Context, j Job) {
	now := e.now()
	if wait := e.lim.Take(j.Chat, now); wait > 0 {
		e.settle(ctx, j, Outcome{Action: Wait, After: wait})
		return
	}
	e.settle(ctx, j, e.run(ctx, j))
}

// run performs one step; a panic is a failed attempt, never a dead worker.
func (e *Executor) run(ctx context.Context, j Job) (out Outcome) {
	defer func() {
		if r := recover(); r != nil {
			e.log.Error("panic in a job", "job", j.ID, "kind", j.Kind, "panic", r)
			out = Outcome{Action: Transient, Err: errors.New("panic")}
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, e.cfg.StepTimeout)
	defer cancel()
	return e.steps.Run(ctx, j)
}

// settle records the outcome in the queue.
func (e *Executor) settle(ctx context.Context, j Job, o Outcome) {
	now := e.now()
	var err error
	switch o.Action {
	case Done:
		err = e.q.Complete(ctx, j.ID)
	case Wait:
		err = e.q.Defer(ctx, j.ID, now.Add(o.After))
	case Rate:
		after := o.After + time.Second
		e.lim.PauseAll(now.Add(after))
		err = e.q.Defer(ctx, j.ID, now.Add(after))
	case Lost:
		e.health.Lost(ctx, j.Chat, o.Err)
		err = e.q.Fail(ctx, j.ID, "lost rights: "+reason(o.Err))
	case Permanent:
		err = e.q.Fail(ctx, j.ID, reason(o.Err))
	default:
		err = e.backoff(ctx, j, o)
	}
	if err != nil {
		e.log.Warn("settling a job", "job", j.ID, "kind", j.Kind, "err", err)
	}
}

func (e *Executor) backoff(ctx context.Context, j Job, o Outcome) error {
	e.log.Info("job failed", "job", j.ID, "kind", j.Kind, "attempt", j.Attempts, "err", o.Err)
	if j.Attempts >= e.cfg.MaxAttempts {
		return e.q.Fail(ctx, j.ID, "gave up: "+reason(o.Err))
	}
	return e.q.Retry(ctx, j.ID, e.now().Add(Backoff(j.Attempts)), reason(o.Err))
}

// reason is the text kept with a failed job: short, and never more than the
// error's own message (a Bot API error names the method, not the token).
func reason(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// Run works the queue until ctx ends: a pass at every tick, and again at once
// while a pass found the queue full. wake may be nil.
func (e *Executor) Run(ctx context.Context, every time.Duration, wake <-chan struct{}) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		for {
			n, err := e.Tick(ctx)
			if err != nil && ctx.Err() == nil {
				e.log.Warn("job pass failed", "err", err)
			}
			if err != nil || n < e.cfg.Batch {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-wake:
		}
	}
}
