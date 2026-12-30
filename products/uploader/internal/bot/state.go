package bot

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/mrjvadi/platform-sdk-go/redisx"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Conversation state: what the bot is waiting for from a user (a password,
// the files for a code). It lives in Redis (G-21), so a restart or a second
// replica does not forget that an admin is halfway through attaching files.
// The TTL is the expiry; nothing is swept.

// pendingTTL is how long the bot waits for the next step.
const pendingTTL = 10 * time.Minute

// State stores per-user conversation state.
type State interface {
	Get(ctx context.Context, user int64) (pendingState, bool, error)
	Set(ctx context.Context, user int64, st pendingState, ttl time.Duration) error
	Del(ctx context.Context, user int64) error
}

// wire is the stored shape. Kinds are numbers today; the field names make
// a stored value readable in redis-cli.
type wire struct {
	Kind   int    `json:"kind"`
	CodeID string `json:"code_id"`
	Slug   string `json:"slug"`

	// Name and Data carry a lane's pending kind (RegisterPending). The kind
	// travels by name, not by number: a number is assigned at registration
	// and would change when a lane is added, orphaning what Redis holds.
	Name string            `json:"name,omitempty"`
	Data map[string]string `json:"data,omitempty"`
}

func (st pendingState) toWire() wire {
	w := wire{Kind: int(st.kind), CodeID: string(st.codeID), Slug: string(st.slug), Data: st.Map()}
	if st.kind >= pendingFirstRegistered {
		w.Name = pendingKindName(st.kind)
		w.Kind = 0
	}
	return w
}

func (w wire) state() (pendingState, bool) {
	st := pendingState{kind: pendingKind(w.Kind), codeID: code.ID(w.CodeID), slug: code.Slug(w.Slug)}
	if w.Name != "" {
		k, ok := pendingKindByName(w.Name)
		if !ok {
			return pendingState{}, false // a kind this build does not know: no conversation
		}
		st.kind = k
	}
	for k, v := range w.Data {
		st = st.With(k, v)
	}
	return st, true
}

// RedisState keeps state in Redis under "pending:<user>".
type RedisState struct{ r *redisx.Client }

// NewRedisState wraps a client.
func NewRedisState(r *redisx.Client) *RedisState { return &RedisState{r: r} }

func pendingKey(user int64) string { return "pending:" + strconv.FormatInt(user, 10) }

func (s *RedisState) Get(ctx context.Context, user int64) (pendingState, bool, error) {
	raw, err := s.r.Get(ctx, pendingKey(user))
	if errors.Is(err, redisx.ErrNil) {
		return pendingState{}, false, nil
	}
	if err != nil {
		return pendingState{}, false, err
	}
	var w wire
	if err := json.Unmarshal([]byte(raw), &w); err != nil {
		return pendingState{}, false, err
	}
	st, ok := w.state()
	return st, ok, nil
}

func (s *RedisState) Set(ctx context.Context, user int64, st pendingState, ttl time.Duration) error {
	raw, _ := json.Marshal(st.toWire())
	return s.r.Set(ctx, pendingKey(user), string(raw), ttl)
}

func (s *RedisState) Del(ctx context.Context, user int64) error {
	return s.r.Del(ctx, pendingKey(user))
}

// MemoryState is for tests and for a bot started without Redis. It is not
// for production with more than one replica, which is why main refuses to
// start without Redis.
type MemoryState struct {
	mu  sync.Mutex
	m   map[int64]memEntry
	now func() time.Time
}

type memEntry struct {
	st      pendingState
	expires time.Time
}

// NewMemoryState builds one.
func NewMemoryState(now func() time.Time) *MemoryState {
	if now == nil {
		now = time.Now
	}
	return &MemoryState{m: map[int64]memEntry{}, now: now}
}

func (s *MemoryState) Get(_ context.Context, user int64) (pendingState, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.m[user]
	if !ok {
		return pendingState{}, false, nil
	}
	if s.now().After(e.expires) {
		delete(s.m, user)
		return pendingState{}, false, nil
	}
	return e.st, true, nil
}

func (s *MemoryState) Set(_ context.Context, user int64, st pendingState, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[user] = memEntry{st: st, expires: s.now().Add(ttl)}
	return nil
}

func (s *MemoryState) Del(_ context.Context, user int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, user)
	return nil
}
