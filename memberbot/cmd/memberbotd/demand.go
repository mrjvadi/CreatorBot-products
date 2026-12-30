package main

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/mrjvadi/memberbot/internal/store"
)

// demandLog notes which chats the pool is asked about, at most once an hour per
// chat and caller, off the path that answers the check.
type demandLog struct {
	db  *store.Store
	log *slog.Logger
	ch  chan store.Demand

	mu   sync.Mutex
	seen map[store.Demand]time.Time
}

const (
	demandEvery  = time.Hour
	demandBuffer = 256
	demandMax    = 20_000
)

func newDemandLog(db *store.Store, log *slog.Logger) *demandLog {
	return &demandLog{db: db, log: log, ch: make(chan store.Demand, demandBuffer), seen: map[store.Demand]time.Time{}}
}

// heard takes one check; it never blocks.
func (d *demandLog) heard(chat int64, caller string) {
	key := store.Demand{Chat: chat, Caller: clip(caller)}
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if at, ok := d.seen[key]; ok && now.Sub(at) < demandEvery {
		return
	}
	select {
	case d.ch <- key:
		if len(d.seen) >= demandMax {
			clear(d.seen)
		}
		d.seen[key] = now
	default: // full: the next check of this chat tries again
	}
}

func (d *demandLog) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case key := <-d.ch:
			c, cancel := context.WithTimeout(ctx, 2*time.Second)
			if err := d.db.Demanded(c, key.Chat, key.Caller, time.Now()); err != nil {
				d.log.Warn("recording a checked chat failed", "err", err)
			}
			cancel()
		}
	}
}
