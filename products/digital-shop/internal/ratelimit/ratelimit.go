// Package ratelimit is a small per-key token bucket used on expensive or
// guessable paths (order creation, payment checks, callbacks). Fail-closed:
// when in doubt the caller refuses with a calm "try again shortly".
package ratelimit

import (
	"sync"
	"time"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter allows `burst` immediate actions per key, refilling at `perSec`.
type Limiter struct {
	mu     sync.Mutex
	burst  float64
	perSec float64
	now    func() time.Time
	keys   map[string]*bucket
}

func New(burst int, perSec float64) *Limiter {
	return &Limiter{burst: float64(burst), perSec: perSec, now: time.Now, keys: map[string]*bucket{}}
}

// Allow reports whether one action for key may proceed now.
func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.keys[key]
	if !ok {
		b = &bucket{tokens: l.burst, last: now}
		l.keys[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * l.perSec
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
