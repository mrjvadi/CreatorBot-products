// Package bus is the internal NATS contract of the product.
//
// Subjects:
//   - dl.resolve            request/reply to the central resolver service
//   - dl.job.queued|completed|failed   job lifecycle events
//   - dl.cache.hit, dl.quota.exceeded  sampled stats / cap events
//   - dl.takedown.requested            removal request for platform admin
//   - subscription.activated           CRM timeline
//
// Every event carries event_id + instance_id; consumers dedupe on
// event_id. Money subjects (pay.*) are NOT defined here: they belong to
// botpay and are reached only through the shared kit/payments interface.
package bus

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// Subjects used by this product.
const (
	SubjectResolve           = "dl.resolve"
	SubjectJobQueued         = "dl.job.queued"
	SubjectJobCompleted      = "dl.job.completed"
	SubjectJobFailed         = "dl.job.failed"
	SubjectCacheHit          = "dl.cache.hit"
	SubjectQuotaExceeded     = "dl.quota.exceeded"
	SubjectTakedownRequested = "dl.takedown.requested"
	SubjectSubscriptionOn    = "subscription.activated"
)

// Event is the envelope of every published message.
type Event struct {
	EventID    string         `json:"event_id"`
	InstanceID string         `json:"instance_id"`
	At         time.Time      `json:"at"`
	Data       map[string]any `json:"data,omitempty"`
}

// Bus is the NATS surface the product needs. The production implementation
// wraps nats.go with the service HMAC identity (bot_<BotID>); tests and
// local runs use Mock. A nil Bus is a wiring error and fails closed where
// an event is required for correctness (see service).
type Bus interface {
	Publish(ctx context.Context, subject string, ev Event) error
	Request(ctx context.Context, subject string, payload []byte) ([]byte, error)
}

var seqMu sync.Mutex
var seq int64

// NewEvent builds an envelope with a unique id.
func NewEvent(instanceID string, data map[string]any) Event {
	seqMu.Lock()
	seq++
	n := seq
	seqMu.Unlock()
	return Event{
		EventID:    fmt.Sprintf("dl-%d-%d", time.Now().UnixNano(), n),
		InstanceID: instanceID,
		At:         time.Now().UTC(),
		Data:       data,
	}
}

// Mock records everything; no network. Request replies via Handler if set.
type Mock struct {
	mu        sync.Mutex
	Published []Published
	Handler   func(subject string, payload []byte) ([]byte, error)
	Err       error // when set, Publish/Request fail (fail-closed tests)
}

// Published is one recorded message.
type Published struct {
	Subject string
	Event   Event
}

// Publish implements Bus.
func (m *Mock) Publish(_ context.Context, subject string, ev Event) error {
	if m.Err != nil {
		return m.Err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Published = append(m.Published, Published{subject, ev})
	return nil
}

// Request implements Bus.
func (m *Mock) Request(_ context.Context, subject string, payload []byte) ([]byte, error) {
	if m.Err != nil {
		return nil, m.Err
	}
	if m.Handler == nil {
		return nil, fmt.Errorf("bus mock: no handler for %s", subject)
	}
	return m.Handler(subject, payload)
}

// Subjects returns the subjects published so far (tests).
func (m *Mock) Subjects() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.Published))
	for i, p := range m.Published {
		out[i] = p.Subject
	}
	return out
}

// Marshal is a small helper for request payloads.
func Marshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// Snapshot returns a copy of published messages (tests).
func (m *Mock) Snapshot() []Published {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Published{}, m.Published...)
}
