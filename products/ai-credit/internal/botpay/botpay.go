// Package botpay is the boundary to the platform money service.
//
// THE BOUNDARY, stated once and clearly:
//   - botpay owns real money and wallet balances (TON/toman/Stars).
//     It is the only writer of balances, reached over NATS pay.*.
//   - This bot's credit ledger (internal/ledger) owns usage units
//     only. A credit is not money, has no cash value, cannot be
//     withdrawn, and is never converted to or from a wallet balance
//     by this product.
//   - Revenue of this product is the monthly bot rent (single/bulk),
//     collected by the platform — not by this bot. The free plan runs
//     with mandatory platform ads.
//
// So this package only *reads* subscription state from botpay to know
// whether the instance may run. It deliberately exposes no deduct /
// credit / escrow operation: this product never intermediates other
// people's money.
package botpay

import (
	"context"
	"sync"
	"time"
)

// Subscription is the rent state of one instance, as botpay reports it.
type Subscription struct {
	InstanceID string
	Active     bool
	Plan       string // free | single | bulk
	PaidUntil  time.Time
}

// Client is the read-only botpay contract this product needs.
type Client interface {
	Subscription(ctx context.Context, instanceID string) (Subscription, error)
}

// Mock is a fake botpay for tests and demo mode (fake data only).
type Mock struct {
	mu   sync.Mutex
	subs map[string]Subscription
	// Calls counts lookups, for tests.
	Calls int
}

func NewMock() *Mock { return &Mock{subs: map[string]Subscription{}} }

// Set registers a fake subscription.
func (m *Mock) Set(s Subscription) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subs[s.InstanceID] = s
}

func (m *Mock) Subscription(_ context.Context, instanceID string) (Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Calls++
	if s, ok := m.subs[instanceID]; ok {
		return s, nil
	}
	// Unknown instance: inactive, fail-closed.
	return Subscription{InstanceID: instanceID, Active: false}, nil
}
