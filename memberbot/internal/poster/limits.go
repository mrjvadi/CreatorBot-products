package poster

import (
	"strconv"
	"sync"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
)

// Per customer and per bot: a burst, then a steady rate per hour.
const (
	instanceBurst, instancePerHour = 20, 120
	botBurst, botPerHour           = 30, 900
)

type bucket struct {
	tokens float64
	at     time.Time
}

type limits struct {
	mu        sync.Mutex
	now       func() time.Time
	instances map[string]*bucket
	bots      map[int64]*bucket
	paused    map[int64]time.Time // Telegram's retry_after
}

func newLimits(now func() time.Time) *limits {
	return &limits{now: now, instances: map[string]*bucket{}, bots: map[int64]*bucket{}, paused: map[int64]time.Time{}}
}

func refill(b *bucket, now time.Time, burst, perHour float64) {
	b.tokens = min(burst, b.tokens+now.Sub(b.at).Hours()*perHour)
	b.at = now
}

// take spends one post of the instance and of the bot, or says how long to wait.
func (l *limits) take(instance string, bot int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if until := l.paused[bot]; now.Before(until) {
		return limited(until.Sub(now))
	}
	i := l.instances[instance]
	if i == nil {
		i = &bucket{tokens: instanceBurst, at: now}
		l.instances[instance] = i
	}
	b := l.bots[bot]
	if b == nil {
		b = &bucket{tokens: botBurst, at: now}
		l.bots[bot] = b
	}
	refill(i, now, instanceBurst, instancePerHour)
	refill(b, now, botBurst, botPerHour)
	switch {
	case i.tokens < 1:
		return limited(time.Duration((1 - i.tokens) / instancePerHour * float64(time.Hour)))
	case b.tokens < 1:
		return limited(time.Duration((1 - b.tokens) / botPerHour * float64(time.Hour)))
	}
	i.tokens, b.tokens = i.tokens-1, b.tokens-1
	return nil
}

// pause stops a bot for as long as Telegram asked.
func (l *limits) pause(bot int64, d time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paused[bot] = l.now().Add(max(d, time.Second))
}

func limited(wait time.Duration) *errorsv1.Error {
	return refuse(errorsv1.CodeResourceExhausted, posterv1.ReasonRateLimited, "too many posts, wait").
		WithDetail(posterv1.DetailRetryAfter, strconv.Itoa(int(wait.Seconds())+1))
}
