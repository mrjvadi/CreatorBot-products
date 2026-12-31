// Package natscontract is the versioned NATS contract (v1) shared by
// product bots: per-instance identity from credential, envelope with
// idempotency, and a deny-by-default ACL. No direct DB access between
// services; legacy pay.* and balance writes are denied for product bots.
package natscontract

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const Version = 1

var (
	ErrDenied           = errors.New("kit/natscontract: subject denied by ACL")
	ErrInstanceMismatch = errors.New("kit/natscontract: envelope instance != credential instance")
	ErrBadEnvelope      = errors.New("kit/natscontract: bad envelope")
)

// Identity is the per-instance NATS identity (NKey/user issued per
// instance in production; never a shared product role or shared secret).
type Identity struct {
	InstanceID string
	Product    string // subject prefix, e.g. "channelpost"
}

// Envelope wraps every published event / request payload.
type Envelope struct {
	Version        int             `json:"v"`
	EventID        string          `json:"event_id"`
	InstanceID     string          `json:"instance_id"`
	Subject        string          `json:"subject"`
	OccurredAt     time.Time       `json:"occurred_at"` // server time at publish
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
	Payload        json.RawMessage `json:"payload,omitempty"`
}

// platformReadOnly subjects a product bot may request (read-only plan /
// balance display / ads status). Everything else platform-side is denied.
var platformReadOnly = map[string]bool{
	"botpay.plan.get":      true,
	"botpay.balance.get":   true,
	"ads.bot_status_check": true,
	"kit.payments.open":    true,
	"kit.payments.check":   true,
	// kit.payments.refund removed 2026-12-31 (LAW-NATS-09): refund moves
	// money, it is not read-only and must travel in kit/signedenvelope
	// with RequireSigned, never as an unsigned product-bot publish.
	"kit.membership.check": true,
}

// CanPublish is the ACL: own product prefix or allowlisted platform
// request subjects only. Legacy pay.*, wallet writes, ads view/membership
// forgery subjects and other products' prefixes are denied.
func CanPublish(id Identity, subject string) bool {
	if id.InstanceID == "" || id.Product == "" || subject == "" {
		return false
	}
	if strings.HasPrefix(subject, "pay.") || strings.Contains(subject, "..") ||
		strings.ContainsAny(subject, "*> ") {
		return false
	}
	if platformReadOnly[subject] {
		return true
	}
	return strings.HasPrefix(subject, id.Product+".")
}

// Validate checks identity, ACL and envelope binding before publish.
func Validate(id Identity, env Envelope) error {
	if env.Version != Version || env.EventID == "" || env.Subject == "" || env.OccurredAt.IsZero() {
		return fmt.Errorf("%w: v/event_id/subject/occurred_at required", ErrBadEnvelope)
	}
	if env.InstanceID != id.InstanceID {
		return ErrInstanceMismatch
	}
	if !CanPublish(id, env.Subject) {
		return fmt.Errorf("%w: %s", ErrDenied, env.Subject)
	}
	return nil
}

// NewEnvelope builds a v1 envelope bound to the credential identity.
func NewEnvelope(id Identity, eventID, subject, idempotencyKey string, now time.Time, payload any) (Envelope, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, err
	}
	env := Envelope{Version: Version, EventID: eventID, InstanceID: id.InstanceID,
		Subject: subject, OccurredAt: now, IdempotencyKey: idempotencyKey, Payload: raw}
	if err := Validate(id, env); err != nil {
		return Envelope{}, err
	}
	return env, nil
}
