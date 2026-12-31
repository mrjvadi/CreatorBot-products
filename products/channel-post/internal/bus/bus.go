// Package bus is the product's only link to the rest of the platform:
// NATS subjects, behind an interface so tests use a recording mock and the
// real NATS client is wired in cmd (see README, remaining work).
package bus

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

// Subjects used by this product. Existing platform subjects are reused
// unchanged; channelpost.* are the new ones from the design (§7).
const (
	SubjectPayBalance        = "pay.balance"          // botpay, read-only here
	SubjectAdsBotStatusCheck = "ads.bot_status_check" // ads-bot: active campaign?
	SubjectConfigUpdated     = "config.updated"       // botmanager -> bots
	SubjectChannelConnected  = "channelpost.channel.connected"
	SubjectChannelLost       = "channelpost.channel.lost"
	SubjectPostPublished     = "channelpost.post.published"
	SubjectAdDecided         = "channelpost.ad.decided"
	SubjectStatsDaily        = "channelpost.stats.daily"
)

// Event is the envelope every published event carries. Consumers dedupe on
// EventID; a duplicate event must never double-count anything.
type Event struct {
	EventID    string         `json:"event_id"`
	InstanceID string         `json:"instance_id"`
	OccurredAt time.Time      `json:"occurred_at"`
	Data       map[string]any `json:"data,omitempty"`
}

// Bus is the NATS boundary. Request is req/reply; Publish is fire-and-forget.
type Bus interface {
	Publish(ctx context.Context, subject string, ev Event) error
	Request(ctx context.Context, subject string, payload any, out any) error
}

// Mock is an in-memory Bus for tests and local demo runs. It records every
// publish and answers requests from registered handlers; an unregistered
// subject is an error, so code paths fail closed in tests too.
type Mock struct {
	mu        sync.Mutex
	Published []Published
	handlers  map[string]func(payload json.RawMessage) (any, error)
}

// Published is one recorded publish.
type Published struct {
	Subject string
	Event   Event
}

// NewMock returns an empty recording bus.
func NewMock() *Mock { return &Mock{handlers: map[string]func(json.RawMessage) (any, error){}} }

// On registers a request handler for a subject.
func (m *Mock) On(subject string, h func(payload json.RawMessage) (any, error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.handlers[subject] = h
}

// Publish records the event.
func (m *Mock) Publish(_ context.Context, subject string, ev Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Published = append(m.Published, Published{Subject: subject, Event: ev})
	return nil
}

// Request dispatches to the registered handler, round-tripping through JSON
// exactly like the wire would.
func (m *Mock) Request(_ context.Context, subject string, payload any, out any) error {
	m.mu.Lock()
	h, ok := m.handlers[subject]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("bus: no handler for %s", subject)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	resp, err := h(raw)
	if err != nil {
		return err
	}
	raw, err = json.Marshal(resp)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}

// Subjects returns the subjects of all recorded publishes, in order.
func (m *Mock) Subjects() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.Published))
	for i, p := range m.Published {
		out[i] = p.Subject
	}
	return out
}
