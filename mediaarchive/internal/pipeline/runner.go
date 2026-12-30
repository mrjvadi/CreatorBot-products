package pipeline

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/store"
)

// Runner starts one goroutine per source and waits for them all on shutdown.
type Runner struct {
	w     *Worker
	st    *store.Store
	log   *slog.Logger
	every time.Duration
}

// NewRunner builds a runner that looks for new sources every few seconds.
func NewRunner(w *Worker, st *store.Store, log *slog.Logger) *Runner {
	return &Runner{w: w, st: st, log: log, every: 5 * time.Second}
}

// Run blocks until ctx ends and every source goroutine has returned.
func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup
	started := map[int64]bool{}
	for {
		srcs, err := r.st.Sources(ctx)
		if err != nil && ctx.Err() == nil {
			r.log.Error("list sources", "err", err)
		}
		for _, s := range srcs {
			if started[s.ID] {
				continue
			}
			started[s.ID] = true
			wg.Add(1)
			go func(id int64) {
				defer wg.Done()
				r.loop(ctx, id)
			}(s.ID)
		}
		if !Sleep(ctx, r.every) {
			wg.Wait()
			return
		}
	}
}

func (r *Runner) loop(ctx context.Context, id int64) {
	for {
		wait := r.w.Step(ctx, id)
		if !Sleep(ctx, wait) {
			return
		}
	}
}

// Sleep waits d or until ctx ends; it reports whether the full wait passed.
func Sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
