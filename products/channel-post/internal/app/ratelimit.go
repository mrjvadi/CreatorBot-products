package app

import (
	"sync"
	"time"
)

// rateLimiter is a small token bucket per key (instance+actor+action).
// It caps expensive/guessable paths: composing, inbox submissions, clicks.
type rateLimiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func newRateLimiter() *rateLimiter { return &rateLimiter{buckets: map[string]*bucket{}} }

// allow consumes one token. capacity is the burst, refillPerSec the rate.
func (r *rateLimiter) allow(key string, capacity, refillPerSec float64, now time.Time) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	b, ok := r.buckets[key]
	if !ok {
		b = &bucket{tokens: capacity, last: now}
		r.buckets[key] = b
	}
	b.tokens += now.Sub(b.last).Seconds() * refillPerSec
	if b.tokens > capacity {
		b.tokens = capacity
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
