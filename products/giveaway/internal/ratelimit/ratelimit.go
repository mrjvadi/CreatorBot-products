// Package ratelimit محدودیت نرخ ساده پنجره ثابت برای مسیرهای پرهزینه و
// حدس‌پذیر (چک عضویت، کلیک دکمه، شرکت) است. در استقرار می‌تواند روی
// kit/ratelimit سوار شود؛ قرارداد همین است.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter حداکثر n رویداد در هر پنجره برای هر کلید اجازه می‌دهد.
type Limiter struct {
	mu     sync.Mutex
	n      int
	window time.Duration
	hits   map[string][]time.Time
	now    func() time.Time
}

func New(n int, window time.Duration, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{n: n, window: window, hits: map[string][]time.Time{}, now: now}
}

// Allow اگر رویداد مجاز است true و زمان انتظار تقریبی در صورت رد را برمی‌گرداند.
func (l *Limiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	cut := now.Add(-l.window)
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.n {
		l.hits[key] = kept
		return false, kept[0].Add(l.window).Sub(now)
	}
	l.hits[key] = append(kept, now)
	return true, 0
}
