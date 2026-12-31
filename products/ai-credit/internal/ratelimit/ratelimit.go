// Package ratelimit is a small per-key limiter for expensive actions
// (AI requests, callbacks). In production kit/ratelimit provides the
// same contract; this keeps the product buildable offline.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter allows at most Limit events per Window per key, and at most
// MaxConcurrent in-flight operations per key.
type Limiter struct {
	mu            sync.Mutex
	now           func() time.Time
	Limit         int
	Window        time.Duration
	MaxConcurrent int
	hits          map[string][]time.Time
	inflight      map[string]int
}

// New builds a limiter; zero values disable that dimension.
func New(limit int, window time.Duration, maxConcurrent int) *Limiter {
	return &Limiter{
		now: time.Now, Limit: limit, Window: window,
		MaxConcurrent: maxConcurrent,
		hits:          map[string][]time.Time{}, inflight: map[string]int{},
	}
}

// Allow records an event for key and reports whether it is within limit.
func (l *Limiter) Allow(key string) bool {
	if l.Limit <= 0 {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cutoff := now.Add(-l.Window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.Limit {
		l.hits[key] = kept
		return false
	}
	l.hits[key] = append(kept, now)
	return true
}

// Acquire takes a concurrency slot; release must be called when done.
// Returns false when the key already runs MaxConcurrent operations.
func (l *Limiter) Acquire(key string) (release func(), ok bool) {
	if l.MaxConcurrent <= 0 {
		return func() {}, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inflight[key] >= l.MaxConcurrent {
		return nil, false
	}
	l.inflight[key]++
	return func() {
		l.mu.Lock()
		l.inflight[key]--
		l.mu.Unlock()
	}, true
}
