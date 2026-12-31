package inbox

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// NATS subjects (design §6.2). Payloads carry instance_id, thread code and
// time only — never message text, never a raw Telegram id. Events are not
// economic; consumers (CRM aggregates, fraud-engine) dedupe on EventID.
const (
	SubjectMessageReceived = "anon.inbox.message_received"
	SubjectReplied         = "anon.inbox.replied"
	SubjectThreadClosed    = "anon.thread.closed"
	SubjectBlockCreated    = "anon.block.created"
	SubjectReportCreated   = "anon.report.created"
	SubjectAbuseThreshold  = "anon.abuse.threshold_crossed"
)

// Event is the wire payload for every subject above.
type Event struct {
	EventID    string     `json:"event_id"`
	InstanceID InstanceID `json:"instance_id"`
	Code       string     `json:"code,omitempty"`
	Category   string     `json:"category,omitempty"`
	At         time.Time  `json:"at"`
}

// Publisher is the internal-bus boundary. Production wiring publishes to
// NATS (the platform's only internal transport); tests use MockPublisher.
// A publish failure never blocks or duplicates a user message: these events
// feed aggregates and abuse scoring, not money.
type Publisher interface {
	Publish(ctx context.Context, subject string, ev Event) error
}

// MockPublisher records events for tests and the demo.
type MockPublisher struct {
	mu     sync.Mutex
	Events []PublishedEvent
	Err    error // if set, Publish returns it (failure-path tests)
}

type PublishedEvent struct {
	Subject string
	Event   Event
}

func (m *MockPublisher) Publish(_ context.Context, subject string, ev Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	m.Events = append(m.Events, PublishedEvent{subject, ev})
	return nil
}

// Subjects returns just the subjects, in order, for assertions.
func (m *MockPublisher) Subjects() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.Events))
	for i, e := range m.Events {
		out[i] = e.Subject
	}
	return out
}

func newEventID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Upgrader is the only payment-adjacent boundary, and it does not take
// money: it asks the host product to start its existing subscription
// upgrade flow. Production wiring calls kit/payments, which talks to
// botpay over NATS (pay.deduct with a unique idempotent ref, automatic
// refund if activation fails — design §6.3). This feature never builds its
// own payment path, never holds user money, and charges senders nothing:
// revenue is the host bot's monthly subscription (free plan = ads).
type Upgrader interface {
	// RequestUpgrade returns an opaque checkout reference/URL for the host
	// bot's upgrade screen. months is the subscription length the owner
	// picked; pricing and TON/toman/dollar display are the host's job.
	RequestUpgrade(ctx context.Context, inst InstanceID, months int, idempotencyKey string) (checkoutRef string, err error)
}

// MockUpgrader records upgrade requests for tests and the demo.
type MockUpgrader struct {
	mu       sync.Mutex
	Requests []UpgradeRequest
}

type UpgradeRequest struct {
	InstanceID     InstanceID
	Months         int
	IdempotencyKey string
}

func (m *MockUpgrader) RequestUpgrade(_ context.Context, inst InstanceID, months int, idem string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Requests = append(m.Requests, UpgradeRequest{inst, months, idem})
	return "mock-checkout://" + string(inst), nil
}
