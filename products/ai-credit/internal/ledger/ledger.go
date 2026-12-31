// Package ledger is the credit book of the ai-credit bot.
//
// A credit is NOT money: it is one prepaid request on one tier, inside
// one rented instance. Money and wallet balances live only in botpay;
// checkout (if ever enabled) lives only in kit/payments. This ledger
// never moves money — it only grants, reserves, settles and refunds
// usage units.
//
// Safety properties (the heart of the product):
//   - Atomic reserve: balance check and deduction happen under one lock
//     (in Postgres: one conditional UPDATE ... WHERE balance >= 1 with
//     the affected-row count checked). Two simultaneous taps = one charge.
//   - Fail-closed: no credit, no provider call. Reserve fails first.
//   - Idempotent reserve/settle/refund: every request carries a unique
//     key (instance_id + telegram update_id). A redelivered update or a
//     retry never charges twice and never refunds twice.
//   - Instance isolation: every lot and reservation is keyed by
//     instance_id first; no query can cross instances.
//   - Expiry: lots expire, daily-quota lots at end of day; stale
//     reservations are swept and refunded automatically.
package ledger

import (
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/mrjvadi/products/ai-credit/internal/model"
)

var (
	// ErrNoCredit means the balance of that tier is empty (fail-closed).
	ErrNoCredit = errors.New("ledger: no credit for this tier")
	// ErrDailyCap means the per-user daily request cap is reached.
	ErrDailyCap = errors.New("ledger: daily user cap reached")
	// ErrCostCap means the instance daily worst-case cost cap is reached.
	ErrCostCap = errors.New("ledger: daily cost cap reached")
	// ErrNotFound means no reservation exists for the key in this instance.
	ErrNotFound = errors.New("ledger: reservation not found")
	// ErrConflict means the idempotency key was reused with other parameters.
	ErrConflict = errors.New("ledger: idempotency key reused with different parameters")
)

// Lot is a batch of credits granted together, with one expiry.
type Lot struct {
	InstanceID string
	UserID     int64
	Tier       model.Tier
	Source     model.Source
	Remaining  int
	GrantedAt  time.Time
	ExpiresAt  time.Time
	Ref        string // grant reference (idempotency for grants)
}

// Status is the state of a reservation.
type Status string

const (
	StatusReserved Status = "reserved"
	StatusSettled  Status = "settled"
	StatusRefunded Status = "refunded"
	StatusExpired  Status = "expired" // stale reservation, auto-refunded
)

// Reservation is one charged request. Key is the idempotency key.
type Reservation struct {
	InstanceID string
	Key        string
	UserID     int64
	Tier       model.Tier
	Status     Status
	// WorstCostMicroUSD is counted against the daily cost cap at reserve
	// time, so the cap holds even if every request maxes its tokens.
	WorstCostMicroUSD  int64
	ActualCostMicroUSD int64
	FromDailyQuota     bool
	CreatedAt          time.Time
	DecidedAt          time.Time
	// Result caches the provider answer so a redelivered update returns
	// the same answer without a second charge or provider call.
	Result string

	// allocations remembers which lots paid, so a refund restores the
	// exact lots (and their expiries) instead of minting fresh credit.
	allocations []allocation
}

type allocation struct {
	lotIndex int
	amount   int
}

// Usage is one settled/refunded line for history and panel stats.
// It stores metadata only — never prompt or answer text.
type Usage struct {
	InstanceID   string
	UserID       int64
	Tier         model.Tier
	Status       Status
	CostMicroUSD int64
	Cached       bool
	At           time.Time
}

// Ledger is the in-memory implementation used by tests and demo mode.
// The production store implements the same contract on Postgres with
// conditional updates and compound (instance_id, ...) unique indexes.
type Ledger struct {
	mu           sync.Mutex
	now          func() time.Time
	lots         []*Lot
	reservations map[string]*Reservation // instance\x00key
	grants       map[string]bool         // instance\x00ref
	usage        []Usage
}

// New creates an empty ledger. now may be nil (real clock); tests inject
// a fake clock for expiry and daily-cap checks.
func New(now func() time.Time) *Ledger {
	if now == nil {
		now = time.Now
	}
	return &Ledger{
		now:          now,
		reservations: map[string]*Reservation{},
		grants:       map[string]bool{},
	}
}

func key2(a, b string) string { return a + "\x00" + b }

// Grant adds credits to a user. ref makes the grant idempotent: granting
// the monthly pool or the daily quota twice with the same ref is a no-op
// the second time. Returns true when credits were actually added.
func (l *Ledger) Grant(instanceID string, userID int64, tier model.Tier, amount int, source model.Source, ref string, expiresAt time.Time) bool {
	if amount <= 0 || instanceID == "" || !tier.Valid() {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if ref != "" {
		if l.grants[key2(instanceID, ref)] {
			return false
		}
		l.grants[key2(instanceID, ref)] = true
	}
	now := l.now()
	if expiresAt.IsZero() {
		expiresAt = now.Add(model.CreditExpiry)
	}
	l.lots = append(l.lots, &Lot{
		InstanceID: instanceID, UserID: userID, Tier: tier, Source: source,
		Remaining: amount, GrantedAt: now, ExpiresAt: expiresAt, Ref: ref,
	})
	return true
}

// Balance returns the usable credit of one user on one tier in one
// instance. Expired lots never count.
func (l *Ledger) Balance(instanceID string, userID int64, tier model.Tier) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.balanceLocked(instanceID, userID, tier)
}

func (l *Ledger) balanceLocked(instanceID string, userID int64, tier model.Tier) int {
	now := l.now()
	total := 0
	for _, lot := range l.lots {
		if lot.InstanceID == instanceID && lot.UserID == userID && lot.Tier == tier && now.Before(lot.ExpiresAt) {
			total += lot.Remaining
		}
	}
	return total
}

// Balances returns every tier balance of a user in one instance.
func (l *Ledger) Balances(instanceID string, userID int64) map[model.Tier]int {
	out := map[model.Tier]int{}
	for _, t := range model.AllTiers {
		out[t] = l.Balance(instanceID, userID, t)
	}
	return out
}

// ReserveRequest describes one atomic reservation attempt.
type ReserveRequest struct {
	InstanceID string
	Key        string // idempotency key, unique per request
	UserID     int64
	Tier       model.Tier
	// WorstCostMicroUSD is charged against the daily cost cap now.
	WorstCostMicroUSD int64
	// DailyUserCap / DailyCostCapMicroUSD: zero disables that cap.
	DailyUserCap         int
	DailyCostCapMicroUSD int64
}

// Reserve atomically checks caps and balance and deducts one credit.
// Calling it again with the same key returns the same reservation
// without deducting again (retry / redelivered update safety). Reusing
// the key for a different user or tier is a conflict, never a charge.
func (l *Ledger) Reserve(req ReserveRequest) (*Reservation, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()

	if existing, ok := l.reservations[key2(req.InstanceID, req.Key)]; ok {
		if existing.UserID != req.UserID || existing.Tier != req.Tier {
			return nil, ErrConflict
		}
		cp := *existing
		return &cp, nil
	}

	// Caps first, all before any deduction (fail-closed).
	if req.DailyUserCap > 0 && l.userTodayLocked(req.InstanceID, req.UserID, now) >= req.DailyUserCap {
		return nil, ErrDailyCap
	}
	if req.DailyCostCapMicroUSD > 0 &&
		l.costTodayLocked(req.InstanceID, now)+req.WorstCostMicroUSD > req.DailyCostCapMicroUSD {
		return nil, ErrCostCap
	}

	// Pick lots: daily quota first, then nearest expiry (design rule).
	idx := l.spendableLotsLocked(req.InstanceID, req.UserID, req.Tier, now)
	if len(idx) == 0 {
		return nil, ErrNoCredit
	}
	lot := l.lots[idx[0]]
	lot.Remaining--
	res := &Reservation{
		InstanceID: req.InstanceID, Key: req.Key, UserID: req.UserID,
		Tier: req.Tier, Status: StatusReserved,
		WorstCostMicroUSD: req.WorstCostMicroUSD,
		FromDailyQuota:    lot.Source == model.SourceDailyQuota,
		CreatedAt:         now,
		allocations:       []allocation{{lotIndex: idx[0], amount: 1}},
	}
	l.reservations[key2(req.InstanceID, req.Key)] = res
	cp := *res
	return &cp, nil
}

func (l *Ledger) spendableLotsLocked(instanceID string, userID int64, tier model.Tier, now time.Time) []int {
	var idx []int
	for i, lot := range l.lots {
		if lot.InstanceID == instanceID && lot.UserID == userID && lot.Tier == tier &&
			lot.Remaining > 0 && now.Before(lot.ExpiresAt) {
			idx = append(idx, i)
		}
	}
	sort.Slice(idx, func(a, b int) bool {
		la, lb := l.lots[idx[a]], l.lots[idx[b]]
		da, db := la.Source == model.SourceDailyQuota, lb.Source == model.SourceDailyQuota
		if da != db {
			return da
		}
		return la.ExpiresAt.Before(lb.ExpiresAt)
	})
	return idx
}

func sameDay(a, b time.Time) bool {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	return ay == by && am == bm && ad == bd
}

func (l *Ledger) userTodayLocked(instanceID string, userID int64, now time.Time) int {
	n := 0
	for _, r := range l.reservations {
		if r.InstanceID == instanceID && r.UserID == userID &&
			r.Status != StatusRefunded && r.Status != StatusExpired && sameDay(r.CreatedAt, now) {
			n++
		}
	}
	return n
}

func (l *Ledger) costTodayLocked(instanceID string, now time.Time) int64 {
	var sum int64
	for _, r := range l.reservations {
		if r.InstanceID == instanceID && r.Status != StatusRefunded &&
			r.Status != StatusExpired && sameDay(r.CreatedAt, now) {
			sum += r.WorstCostMicroUSD
		}
	}
	return sum
}

// Settle marks a reservation consumed and records the actual provider
// cost and the answer (for idempotent redelivery). Settling twice is a
// no-op; settling a refunded reservation is refused.
func (l *Ledger) Settle(instanceID, key string, actualCostMicroUSD int64, result string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.reservations[key2(instanceID, key)]
	if !ok {
		return ErrNotFound
	}
	switch r.Status {
	case StatusSettled:
		return nil // idempotent
	case StatusReserved:
		r.Status = StatusSettled
		r.ActualCostMicroUSD = actualCostMicroUSD
		r.Result = result
		r.DecidedAt = l.now()
		l.usage = append(l.usage, Usage{
			InstanceID: instanceID, UserID: r.UserID, Tier: r.Tier,
			Status: StatusSettled, CostMicroUSD: actualCostMicroUSD, At: r.DecidedAt,
		})
		return nil
	default:
		return ErrConflict
	}
}

// Refund returns the credit to the exact lots it came from. Refunding
// twice is a no-op; a settled reservation can never be refunded here.
func (l *Ledger) Refund(instanceID, key string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.reservations[key2(instanceID, key)]
	if !ok {
		return ErrNotFound
	}
	return l.refundLocked(r, StatusRefunded)
}

func (l *Ledger) refundLocked(r *Reservation, status Status) error {
	switch r.Status {
	case StatusRefunded, StatusExpired:
		return nil // idempotent
	case StatusReserved:
		for _, a := range r.allocations {
			l.lots[a.lotIndex].Remaining += a.amount
		}
		r.Status = status
		r.DecidedAt = l.now()
		l.usage = append(l.usage, Usage{
			InstanceID: r.InstanceID, UserID: r.UserID, Tier: r.Tier,
			Status: status, At: r.DecidedAt,
		})
		return nil
	default:
		return ErrConflict
	}
}

// SweepStale refunds reservations left reserved longer than maxAge
// (crash between reserve and settle). Returns how many were refunded.
func (l *Ledger) SweepStale(maxAge time.Duration) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	n := 0
	for _, r := range l.reservations {
		if r.Status == StatusReserved && now.Sub(r.CreatedAt) > maxAge {
			if l.refundLocked(r, StatusExpired) == nil {
				n++
			}
		}
	}
	return n
}

// Get returns a copy of a reservation within one instance.
func (l *Ledger) Get(instanceID, key string) (*Reservation, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	r, ok := l.reservations[key2(instanceID, key)]
	if !ok {
		return nil, false
	}
	cp := *r
	return &cp, true
}

// History returns recent usage of one user in one instance, newest
// first, for the bot history page and the panel.
func (l *Ledger) History(instanceID string, userID int64, limit int) []Usage {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []Usage
	for i := len(l.usage) - 1; i >= 0 && len(out) < limit; i-- {
		u := l.usage[i]
		if u.InstanceID == instanceID && (userID == 0 || u.UserID == userID) {
			out = append(out, u)
		}
	}
	return out
}

// Stats aggregates one instance for the panel overview. Other instances
// are invisible here by construction.
type Stats struct {
	SettledToday   int
	RefundedToday  int
	CostTodayMicro int64
	OpenCredit     map[model.Tier]int // unspent, unexpired credit
	Users          int
}

// Stats returns the aggregate view of exactly one instance.
func (l *Ledger) Stats(instanceID string) Stats {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	st := Stats{OpenCredit: map[model.Tier]int{}}
	users := map[int64]bool{}
	for _, u := range l.usage {
		if u.InstanceID != instanceID || !sameDay(u.At, now) {
			continue
		}
		if u.Status == StatusSettled {
			st.SettledToday++
			st.CostTodayMicro += u.CostMicroUSD
		} else {
			st.RefundedToday++
		}
	}
	for _, lot := range l.lots {
		if lot.InstanceID == instanceID && now.Before(lot.ExpiresAt) {
			st.OpenCredit[lot.Tier] += lot.Remaining
			users[lot.UserID] = true
		}
	}
	st.Users = len(users)
	return st
}
