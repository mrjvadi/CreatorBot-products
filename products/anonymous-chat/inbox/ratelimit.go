package inbox

import (
	"sync"
	"time"
)

// limiter is a bounded token bucket per key, mirroring kit/ratelimit's
// shape (per-replica, bounded map). Keys are instance|senderHash, so one
// instance's spam can never consume another's allowance.
type limiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	maxKeys int
	now     func() time.Time
	buckets map[string]*bucket
	recent  map[string]recentMsg // duplicate-text cooldown
}

type bucket struct {
	tokens float64
	at     time.Time
}

type recentMsg struct {
	hash string
	at   time.Time
}

func newLimiter(perSecond float64, burst, maxKeys int, now func() time.Time) *limiter {
	return &limiter{
		rate: perSecond, burst: float64(burst), maxKeys: maxKeys, now: now,
		buckets: map[string]*bucket{}, recent: map[string]recentMsg{},
	}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.maxKeys {
			l.sweep(now)
		}
		b = &bucket{tokens: l.burst, at: now}
		l.buckets[key] = b
	}
	if el := now.Sub(b.at).Seconds(); el > 0 {
		b.tokens = min(l.burst, b.tokens+el*l.rate)
		b.at = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

// duplicate reports whether the same text hash was seen for key within the
// cooldown, and records it otherwise. Only the hash is kept, never text.
func (l *limiter) duplicate(key, textHash string, cooldown time.Duration) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if r, ok := l.recent[key]; ok && r.hash == textHash && now.Sub(r.at) < cooldown {
		return true
	}
	if len(l.recent) >= l.maxKeys {
		for k, r := range l.recent {
			if now.Sub(r.at) >= cooldown {
				delete(l.recent, k)
			}
		}
	}
	l.recent[key] = recentMsg{textHash, now}
	return false
}

func (l *limiter) sweep(now time.Time) {
	for k, b := range l.buckets {
		if b.tokens+now.Sub(b.at).Seconds()*l.rate >= l.burst {
			delete(l.buckets, k)
		}
	}
	if len(l.buckets) < l.maxKeys {
		return
	}
	n := 0
	for k := range l.buckets {
		delete(l.buckets, k)
		if n++; n >= l.maxKeys/2 {
			return
		}
	}
}
