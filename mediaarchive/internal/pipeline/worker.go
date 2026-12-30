package pipeline

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/mrjvadi/mediaarchive/internal/store"
	"github.com/mrjvadi/mediaarchive/internal/tg"
)

// Worker does one source's work, one unit per Step. It holds no state that a
// restart would lose except when a source was last polled.
type Worker struct {
	st    *store.Store
	tgFor func(account string) Telegram
	cfg   Config
	now   func() time.Time
	pace  *Pacer
	log   *slog.Logger

	mu       sync.Mutex
	lastPoll map[int64]time.Time
	held     map[int64]heldAlbum
}

// NewWorker builds a worker. now and tgFor are injected so tests control time
// and Telegram.
func NewWorker(st *store.Store, tgFor func(string) Telegram, cfg Config, now func() time.Time, log *slog.Logger) *Worker {
	cfg = cfg.Defaults()
	return &Worker{st: st, tgFor: tgFor, cfg: cfg, now: now, pace: NewPacer(cfg.GlobalGap), log: log,
		lastPoll: map[int64]time.Time{}, held: map[int64]heldAlbum{}}
}

const idleWait = 5 * time.Second

// Step does at most one unit of work for the source and returns how long the
// caller should wait before the next Step.
func (w *Worker) Step(ctx context.Context, sourceID int64) time.Duration {
	src, err := w.st.Source(ctx, sourceID)
	if err != nil {
		w.log.Error("source unreadable", "source", sourceID, "err", err)
		return 10 * time.Second
	}
	now := w.now()
	if src.State != "running" {
		return idleWait
	}
	if src.PauseUntil != nil && now.Before(*src.PauseUntil) {
		return src.PauseUntil.Sub(now)
	}
	tgx := w.tgFor(src.Account)
	if w.pollDue(src.ID, now) {
		w.markPolled(src.ID, now)
		if err := w.ingestNew(ctx, src, tgx); err != nil {
			w.sourceError(ctx, src, "read new posts", err)
			return idleWait
		}
	}
	it, err := w.st.NextItem(ctx, src.ID, now)
	switch {
	case err == nil:
		return w.unit(ctx, src, tgx, it)
	case !errors.Is(err, store.ErrNotFound):
		w.log.Error("next item", "source", src.ID, "err", err)
		return 10 * time.Second
	}
	return w.backfill(ctx, src, tgx, now)
}

// unit runs one item step if the pace allows it.
func (w *Worker) unit(ctx context.Context, src store.Source, tgx Telegram, it store.Item) time.Duration {
	if wait := w.pace.Take(src.ID, src.RatePerMin, w.now()); wait > 0 {
		return wait
	}
	w.process(ctx, src, tgx, it)
	return time.Second
}

func (w *Worker) pollDue(id int64, now time.Time) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	last, ok := w.lastPoll[id]
	return !ok || now.Sub(last) >= w.cfg.PollEvery
}

func (w *Worker) markPolled(id int64, now time.Time) {
	w.mu.Lock()
	w.lastPoll[id] = now
	w.mu.Unlock()
}

// sourceError records a failure that is the source's, not one item's: after
// PauseAfter in a row the source is paused and the operator told once.
func (w *Worker) sourceError(ctx context.Context, src store.Source, op string, err error) {
	if d, ok := tg.IsFlood(err); ok {
		w.floodPause(ctx, src.ID, d)
		return
	}
	msg := op + ": " + errText(err)
	paused, notify, rerr := w.st.RecordFailure(ctx, src.ID, msg, w.cfg.PauseAfter)
	if rerr != nil {
		w.log.Error("record failure", "source", src.ID, "err", rerr)
	}
	w.log.Warn("source error", "source", src.ID, "op", op, "err", errText(err))
	if paused && notify {
		w.log.Error("source paused after repeated failures: operator action needed", "source", src.ID, "last", msg)
	}
}

func (w *Worker) floodPause(ctx context.Context, id int64, d time.Duration) {
	until := w.now().Add(d + time.Second)
	if err := w.st.PauseUntil(ctx, id, until); err != nil {
		w.log.Error("pause until", "source", id, "err", err)
	}
	w.log.Warn("flood wait obeyed", "source", id, "seconds", int(d.Seconds()))
}

// errText is an error's text without anything a message could have put in it.
func errText(err error) string {
	var e *tg.Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "error"
}
