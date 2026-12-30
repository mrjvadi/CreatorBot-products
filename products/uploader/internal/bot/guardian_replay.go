package bot

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/redisx"
)

// Replay is the small shared memory the guardian tickets need: a nonce that
// may be claimed once, and a short-lived "this user came through a ticket for
// this code" mark that carries a ticket across a join wall or a password
// prompt. Redis in production (several replicas must agree), memory when the
// bot is started without one (tests, a single process).
type Replay interface {
	// Claim reports true for the first caller of key and false for every
	// later one until ttl has passed.
	Claim(ctx context.Context, key string, ttl time.Duration) (bool, error)
	Put(ctx context.Context, key, value string, ttl time.Duration) error
	Get(ctx context.Context, key string) (string, bool, error)
	Del(ctx context.Context, key string) error
}

// RedisReplay keeps it in Redis, under the instance's namespace.
type RedisReplay struct{ r *redisx.Client }

// NewRedisReplay wraps a client.
func NewRedisReplay(r *redisx.Client) *RedisReplay { return &RedisReplay{r: r} }

func (s *RedisReplay) Claim(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	n, err := s.r.Incr(ctx, key, 1, ttl) // atomic; the TTL is set when the key is created
	return n == 1, err
}

func (s *RedisReplay) Put(ctx context.Context, key, value string, ttl time.Duration) error {
	return s.r.Set(ctx, key, value, ttl)
}

func (s *RedisReplay) Get(ctx context.Context, key string) (string, bool, error) {
	v, err := s.r.Get(ctx, key)
	if errors.Is(err, redisx.ErrNil) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (s *RedisReplay) Del(ctx context.Context, key string) error { return s.r.Del(ctx, key) }

// MemoryReplay is the in-process fallback.
type MemoryReplay struct {
	mu  sync.Mutex
	m   map[string]memReplay
	now func() time.Time
}

type memReplay struct {
	v       string
	expires time.Time
}

// NewMemoryReplay builds one.
func NewMemoryReplay(now func() time.Time) *MemoryReplay {
	if now == nil {
		now = time.Now
	}
	return &MemoryReplay{m: map[string]memReplay{}, now: now}
}

func (s *MemoryReplay) live(key string) (memReplay, bool) {
	e, ok := s.m[key]
	if ok && !s.now().Before(e.expires) {
		delete(s.m, key)
		return memReplay{}, false
	}
	return e, ok
}

func (s *MemoryReplay) Claim(_ context.Context, key string, ttl time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.live(key); ok {
		return false, nil
	}
	s.m[key] = memReplay{expires: s.now().Add(ttl)}
	return true, nil
}

func (s *MemoryReplay) Put(_ context.Context, key, value string, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = memReplay{v: value, expires: s.now().Add(ttl)}
	return nil
}

func (s *MemoryReplay) Get(_ context.Context, key string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.live(key)
	return e.v, ok, nil
}

func (s *MemoryReplay) Del(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}
