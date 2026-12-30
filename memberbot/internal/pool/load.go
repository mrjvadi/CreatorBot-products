package pool

import (
	"sync"
	"time"
)

// load counts events over the last hour in one-minute slots, so "checks per
// hour" is a sliding figure that needs no timer and forgets by itself.
type load struct {
	mu    sync.Mutex
	slots [60]slot
}

type slot struct {
	minute int64 // unix minute the count belongs to
	n      int
}

func (l *load) add(now time.Time) {
	m := now.Unix() / 60
	l.mu.Lock()
	defer l.mu.Unlock()
	s := &l.slots[m%60]
	if s.minute != m {
		*s = slot{minute: m}
	}
	s.n++
}

func (l *load) perHour(now time.Time) int {
	m := now.Unix() / 60
	l.mu.Lock()
	defer l.mu.Unlock()
	total := 0
	for _, s := range l.slots {
		if m-s.minute < 60 && s.minute <= m {
			total += s.n
		}
	}
	return total
}
