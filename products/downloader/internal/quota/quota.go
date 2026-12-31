// Package quota enforces the three daily ceilings that bound cost and
// abuse: per end-user (by tier), per bot instance (unique resolves, by
// owner plan) and per-user concurrency. All state is keyed by instance_id
// first — one customer's usage can never consume another's.
//
// Quota is reserved when a job is accepted (so 50 parallel links cannot
// slip past the cap), committed at the real cost on success (fresh=2
// half-units, cache/dedupe=1) and fully released on failure: a failed
// download never eats quota. Fail-closed: any unknown instance/tier is
// treated as the most restrictive.
package quota

import (
	"errors"
	"sync"
	"time"

	"github.com/mrjvadi/products/downloader/internal/domain"
)

var (
	ErrUserQuota     = errors.New("daily user quota exhausted")
	ErrInstanceQuota = errors.New("daily instance resolve cap reached")
	ErrConcurrency   = errors.New("too many simultaneous downloads")
)

// Cost in half-units.
const (
	CostFresh = 2
	CostCache = 1
)

type dayKey struct {
	instance string
	user     int64
	day      string
}

// Manager is the in-memory quota engine. In production the same counters
// live in Postgres (usage_daily) with instance_id + RLS; the semantics
// (reserve/commit/release) are identical.
type Manager struct {
	mu          sync.Mutex
	now         func() time.Time
	used        map[dayKey]int // committed half-units
	reserved    map[dayKey]int
	inFlight    map[dayKey]int
	instUsed    map[string]int // instance+day -> unique resolves
	instReserve map[string]int
}

// New builds a quota manager.
func New() *Manager {
	return &Manager{
		now: time.Now, used: map[dayKey]int{}, reserved: map[dayKey]int{},
		inFlight: map[dayKey]int{}, instUsed: map[string]int{},
		instReserve: map[string]int{},
	}
}

func (m *Manager) day() string { return m.now().UTC().Format("2006-01-02") }

// Reservation is one user's hold. Exactly one of Commit/Release must be
// called; both are idempotent.
type Reservation struct {
	mgr     *Manager
	key     dayKey
	units   int
	instKey string // "" when no unique resolve is held
	done    bool
}

// ReserveUser holds units for a user and checks concurrency.
// Concurrency is counted here and released by Commit/Release.
func (m *Manager) ReserveUser(instanceID string, userID int64, tier domain.Tier, units int) (*Reservation, error) {
	if instanceID == "" || userID == 0 || units <= 0 {
		return nil, ErrUserQuota // fail closed
	}
	lim := domain.Limits(tier)
	m.mu.Lock()
	defer m.mu.Unlock()
	k := dayKey{instanceID, userID, m.day()}
	if m.inFlight[k] >= lim.Concurrency {
		return nil, ErrConcurrency
	}
	if m.used[k]+m.reserved[k]+units > lim.DailyUnits {
		return nil, ErrUserQuota
	}
	m.reserved[k] += units
	m.inFlight[k]++
	return &Reservation{mgr: m, key: k, units: units}, nil
}

// ReserveInstanceResolve additionally holds one unique-resolve slot of the
// instance plan cap. Call only when a real resolve will happen.
func (r *Reservation) ReserveInstanceResolve(plan domain.InstancePlan) error {
	m := r.mgr
	m.mu.Lock()
	defer m.mu.Unlock()
	ik := r.key.instance + "\x00" + r.key.day
	if m.instUsed[ik]+m.instReserve[ik] >= plan.DailyResolveCap() {
		return ErrInstanceQuota
	}
	m.instReserve[ik]++
	r.instKey = ik
	return nil
}

// Commit settles the reservation at actualUnits (<= reserved; the rest is
// freed) and counts the instance resolve if one was held.
func (r *Reservation) Commit(actualUnits int) {
	m := r.mgr
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.done {
		return
	}
	r.done = true
	if actualUnits < 0 {
		actualUnits = 0
	}
	if actualUnits > r.units {
		actualUnits = r.units
	}
	m.reserved[r.key] -= r.units
	m.used[r.key] += actualUnits
	m.inFlight[r.key]--
	if r.instKey != "" {
		m.instReserve[r.instKey]--
		m.instUsed[r.instKey]++
	}
}

// Release frees the whole reservation (failure path: no quota eaten).
// The instance resolve slot is freed too, so transient failures do not
// burn the owner's daily cap.
func (r *Reservation) Release() {
	m := r.mgr
	m.mu.Lock()
	defer m.mu.Unlock()
	if r.done {
		return
	}
	r.done = true
	m.reserved[r.key] -= r.units
	m.inFlight[r.key]--
	if r.instKey != "" {
		m.instReserve[r.instKey]--
	}
}

// Remaining returns committed+reserved-aware remaining half-units today.
func (m *Manager) Remaining(instanceID string, userID int64, tier domain.Tier) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := dayKey{instanceID, userID, m.day()}
	left := domain.Limits(tier).DailyUnits - m.used[k] - m.reserved[k]
	if left < 0 {
		return 0
	}
	return left
}

// InstanceUsedToday returns committed unique resolves of an instance.
func (m *Manager) InstanceUsedToday(instanceID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.instUsed[instanceID+"\x00"+m.day()]
}
