// Package natsbus is the internal service bus boundary.
//
// Platform rule: services talk only over NATS. This package defines the
// subjects this product uses, an HMAC-signed envelope (same pattern as
// the platform: SERVICE_HMAC_SECRET, fail-closed, short expiry), and an
// in-process mock for tests/demo. Production wires Bus to a real NATS
// connection (JetStream for economic events, with event-id dedup).
package natsbus

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Subjects used by ai-credit (design document, section 7).
const (
	SubjectAIRequest       = "ai.request"          // bot -> ai-gateway (request/reply)
	SubjectUsageSettled    = "ai.usage.settled"    // -> CRM, panel stats
	SubjectCreditExhausted = "ai.credit.exhausted" // -> CRM automation
	SubjectCreditRequested = "ai.credit.requested" // user asked the owner for credit
	SubjectAbuseFlagged    = "ai.abuse.flagged"    // -> review queue
	SubjectPayDeduct       = "pay.deduct"          // botpay (money) — not used for credit
	SubjectPayCredit       = "pay.credit"          // botpay (money) — not used for credit
)

// Envelope wraps every bus message: who, which instance, when, and an
// HMAC so a forged message is refused. Expired envelopes are refused.
type Envelope struct {
	EventID    string          `json:"event_id"`
	InstanceID string          `json:"instance_id"`
	Subject    string          `json:"subject"`
	IssuedAt   time.Time       `json:"issued_at"`
	Payload    json.RawMessage `json:"payload"`
	Signature  string          `json:"signature"`
}

// MaxEnvelopeAge bounds replay: older messages are refused.
const MaxEnvelopeAge = 5 * time.Minute

var ErrBadSignature = errors.New("natsbus: bad signature or expired envelope")

// Sign computes the HMAC of the envelope with the service secret.
// An empty secret is a configuration error (fail-closed), never a
// silently unsigned message.
func Sign(secret string, e *Envelope) error {
	if secret == "" {
		return errors.New("natsbus: empty service secret (fail-closed)")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%s|%s|%s|%d|%s", e.EventID, e.InstanceID, e.Subject, e.IssuedAt.Unix(), e.Payload)
	e.Signature = hex.EncodeToString(mac.Sum(nil))
	return nil
}

// Verify checks signature and freshness.
func Verify(secret string, e Envelope, now time.Time) error {
	if secret == "" || now.Sub(e.IssuedAt) > MaxEnvelopeAge || e.IssuedAt.After(now.Add(time.Minute)) {
		return ErrBadSignature
	}
	cp := e
	if err := Sign(secret, &cp); err != nil {
		return err
	}
	if !hmac.Equal([]byte(cp.Signature), []byte(e.Signature)) {
		return ErrBadSignature
	}
	return nil
}

// Bus is the transport contract. Production: NATS/JetStream.
// Tests and demo: MockBus.
type Bus interface {
	Publish(ctx context.Context, subject string, payload any) error
	Request(ctx context.Context, subject string, payload any) (json.RawMessage, error)
}

// MockBus records published messages and answers requests with a
// registered handler. It proves subjects/payloads in tests without a
// real NATS server.
type MockBus struct {
	mu        sync.Mutex
	Published []Published
	handlers  map[string]func(json.RawMessage) (any, error)
}

// Published is one recorded mock message.
type Published struct {
	Subject string
	Payload json.RawMessage
}

func NewMockBus() *MockBus {
	return &MockBus{handlers: map[string]func(json.RawMessage) (any, error){}}
}

// Handle registers a request handler for a subject (e.g. fake ai-gateway).
func (m *MockBus) Handle(subject string, fn func(json.RawMessage) (any, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers[subject] = fn
}

func (m *MockBus) Publish(_ context.Context, subject string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Published = append(m.Published, Published{Subject: subject, Payload: raw})
	return nil
}

func (m *MockBus) Request(_ context.Context, subject string, payload any) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	fn := m.handlers[subject]
	m.Published = append(m.Published, Published{Subject: subject, Payload: raw})
	m.mu.Unlock()
	if fn == nil {
		return nil, fmt.Errorf("natsbus mock: no handler for %s", subject)
	}
	resp, err := fn(raw)
	if err != nil {
		return nil, err
	}
	return json.Marshal(resp)
}

// Count returns how many messages were published on a subject.
func (m *MockBus) Count(subject string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, p := range m.Published {
		if p.Subject == subject {
			n++
		}
	}
	return n
}
