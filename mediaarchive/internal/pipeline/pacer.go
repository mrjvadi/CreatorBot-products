package pipeline

import (
	"sync"
	"time"
)

// Pacer spaces units of work: a rate per source and a gap between any two
// units on the account, so a backfill cannot hammer Telegram.
type Pacer struct {
	mu     sync.Mutex
	gap    time.Duration
	global time.Time
	perKey map[int64]time.Time
}

// NewPacer builds a pacer with the global gap.
func NewPacer(gap time.Duration) *Pacer {
	return &Pacer{gap: gap, perKey: map[int64]time.Time{}}
}

// Take returns 0 and books a slot when work may start now, or how long to
// wait. ratePerMin is the source's rate.
func (p *Pacer) Take(key int64, ratePerMin int, now time.Time) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	if ratePerMin < 1 {
		ratePerMin = 1
	}
	wait := max(p.perKey[key].Sub(now), p.global.Sub(now))
	if wait > 0 {
		return wait
	}
	p.perKey[key] = now.Add(time.Minute / time.Duration(ratePerMin))
	p.global = now.Add(p.gap)
	return 0
}
