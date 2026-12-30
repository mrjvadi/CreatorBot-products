package bot

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/redisx"
)

// RedisLimiter counts per user per minute in Redis (keys expire by themselves).
type RedisLimiter struct{ R *redisx.Client }

// Hit implements Limiter.
func (l RedisLimiter) Hit(ctx context.Context, user int64, now time.Time) (int64, error) {
	return l.R.Incr(ctx, "rate:"+strconv.FormatInt(user, 10)+":"+strconv.FormatInt(now.Unix()/60, 10), 1, 90*time.Second)
}

// MemoryLimiter is for tests and for a bot without Redis.
type MemoryLimiter struct {
	mu sync.Mutex
	m  map[string]int64
}

// Hit implements Limiter.
func (l *MemoryLimiter) Hit(_ context.Context, user int64, now time.Time) (int64, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil {
		l.m = map[string]int64{}
	}
	min := strconv.FormatInt(now.Unix()/60, 10)
	for k := range l.m { // forget other minutes
		if len(k) < len(min) || k[len(k)-len(min):] != min {
			delete(l.m, k)
		}
	}
	k := strconv.FormatInt(user, 10) + ":" + min
	l.m[k]++
	return l.m[k], nil
}
