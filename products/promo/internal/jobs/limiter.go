package jobs

import (
	"sync"
	"time"
)

// Limits are Telegram's pace: about one message a second to one chat, about
// twenty a minute to one group or channel, and a bounded rate overall.
type Limits struct {
	PerChatGap       time.Duration
	PerChatPerMinute int
	GlobalPerSecond  int
}

// DefaultLimits keeps well inside what Telegram allows a bot.
func DefaultLimits() Limits {
	return Limits{PerChatGap: time.Second, PerChatPerMinute: 18, GlobalPerSecond: 20}
}

// Limiter says how long a call to a chat must wait. It never sleeps: the
// caller puts the job back for that long, so a busy chat does not hold a
// worker. Time is a parameter. Safe for concurrent use.
type Limiter struct {
	lim Limits

	mu     sync.Mutex
	chats  map[int64][]time.Time // recent calls per chat, oldest first
	global []time.Time
	paused time.Time // Telegram told us to stop until then
}

// NewLimiter builds a limiter.
func NewLimiter(l Limits) *Limiter { return &Limiter{lim: l, chats: map[int64][]time.Time{}} }

// Take returns 0 and records the call when it may go now, else how long to
// wait before asking again.
func (l *Limiter) Take(chat int64, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Before(l.paused) {
		return l.paused.Sub(now)
	}
	recent := prune(l.chats[chat], now.Add(-time.Minute))
	l.global = prune(l.global, now.Add(-time.Second))
	wait := time.Duration(0)
	if n := len(recent); n > 0 {
		wait = max(wait, recent[n-1].Add(l.lim.PerChatGap).Sub(now))
		if n >= l.lim.PerChatPerMinute {
			wait = max(wait, recent[n-l.lim.PerChatPerMinute].Add(time.Minute).Sub(now))
		}
	}
	if n := len(l.global); n >= l.lim.GlobalPerSecond {
		wait = max(wait, l.global[n-l.lim.GlobalPerSecond].Add(time.Second).Sub(now))
	}
	if wait > 0 {
		l.keep(chat, recent)
		return wait
	}
	l.global = append(l.global, now)
	l.keep(chat, append(recent, now))
	return 0
}

func (l *Limiter) keep(chat int64, recent []time.Time) {
	if len(recent) == 0 {
		delete(l.chats, chat)
		return
	}
	l.chats[chat] = recent
}

// PauseAll stops every call until the given moment, after a 429.
func (l *Limiter) PauseAll(until time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if until.After(l.paused) {
		l.paused = until
	}
}

// prune drops what happened before cut; ts is oldest first.
func prune(ts []time.Time, cut time.Time) []time.Time {
	i := 0
	for i < len(ts) && ts[i].Before(cut) {
		i++
	}
	return ts[i:]
}
