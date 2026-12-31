// Package botwire is the one shared per-bot wiring contract:
// per-instance credential identity, NATS subjects/envelopes, kit
// entitlement (botpay subscription, fail-closed) and scoped Nil access.
// No real NATS, Telegram, token or key is used in local/sample mode;
// production adapters plug into these interfaces. instance_id always
// comes from the credential, never from a client payload.
package botwire

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrBadCredential = errors.New("wiring: bad per-instance credential")
	ErrNoEntitlement = errors.New("wiring: no active subscription entitlement (fail-closed)")
	ErrBadEnvelope   = errors.New("wiring: bad or expired envelope")
	ErrNilOutOfScope = errors.New("wiring: Nil request out of scope")
	ErrNeedsHumanOK  = errors.New("wiring: sensitive action needs human approval")
)

// Credential is the per-instance identity issued by the platform.
// It is the only source of instance_id for bus subjects and Nil scope.
type Credential struct {
	InstanceID string
	BotKind    string
}

func validToken(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '-' || r == '_'
		if !ok {
			return false
		}
	}
	return true
}

func (c Credential) Validate() error {
	if !validToken(c.InstanceID) || !validToken(c.BotKind) {
		return ErrBadCredential
	}
	return nil
}

// Subject builds a per-instance NATS subject. Wildcards and dots in
// instance/verb are rejected, so one instance cannot subscribe to or
// publish as another.
func Subject(c Credential, verb string) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	parts := strings.Split(verb, ".")
	for _, p := range parts {
		if !validToken(p) {
			return "", ErrBadCredential
		}
	}
	return "svc.v1." + c.BotKind + "." + c.InstanceID + "." + verb, nil
}

// Envelope is the signed bus message. The signing key is per-instance
// (issued with the credential); there is no shared global secret here.
type Envelope struct {
	EventID    string          `json:"event_id"`
	InstanceID string          `json:"instance_id"`
	Subject    string          `json:"subject"`
	IssuedAt   time.Time       `json:"issued_at"`
	Payload    json.RawMessage `json:"payload"`
	Signature  string          `json:"signature"`
}

const MaxEnvelopeAge = 5 * time.Minute

func sign(key []byte, e *Envelope) {
	mac := hmac.New(sha256.New, key)
	fmt.Fprintf(mac, "%s|%s|%s|%d|%s", e.EventID, e.InstanceID, e.Subject, e.IssuedAt.Unix(), e.Payload)
	e.Signature = hex.EncodeToString(mac.Sum(nil))
}

// NewEnvelope builds and signs an envelope bound to the credential.
// A payload instance_id can never override the credential instance.
func NewEnvelope(c Credential, key []byte, verb, eventID string, payload any, now time.Time) (Envelope, error) {
	if len(key) < 16 || eventID == "" {
		return Envelope{}, ErrBadCredential
	}
	subj, err := Subject(c, verb)
	if err != nil {
		return Envelope{}, err
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return Envelope{}, err
	}
	e := Envelope{EventID: eventID, InstanceID: c.InstanceID, Subject: subj, IssuedAt: now.UTC(), Payload: raw}
	sign(key, &e)
	return e, nil
}

// Verify checks signature, freshness and that the envelope belongs to
// exactly this credential instance and subject namespace.
func Verify(c Credential, key []byte, e Envelope, now time.Time) error {
	if err := c.Validate(); err != nil || len(key) < 16 {
		return ErrBadEnvelope
	}
	prefix := "svc.v1." + c.BotKind + "." + c.InstanceID + "."
	if e.InstanceID != c.InstanceID || !strings.HasPrefix(e.Subject, prefix) ||
		now.Sub(e.IssuedAt) > MaxEnvelopeAge || e.IssuedAt.After(now.Add(time.Minute)) {
		return ErrBadEnvelope
	}
	cp := e
	sign(key, &cp)
	if !hmac.Equal([]byte(cp.Signature), []byte(e.Signature)) {
		return ErrBadEnvelope
	}
	return nil
}

// Entitlement is the kit/botpay subscription state for one instance.
// Payment itself lives only in kit/payments and botpay/wallet on TON;
// this bot only reads entitlement and never moves money.
type Entitlement struct {
	InstanceID string
	Active     bool
	Plan       string
	PaidUntil  time.Time
}

type EntitlementChecker interface {
	Entitlement(ctx context.Context, instanceID string) (Entitlement, error)
}

// RequireEntitlement is fail-closed: nil checker, error, inactive,
// expired or another instance's entitlement all refuse service.
func RequireEntitlement(ctx context.Context, chk EntitlementChecker, c Credential, now time.Time) (Entitlement, error) {
	if err := c.Validate(); err != nil {
		return Entitlement{}, err
	}
	if chk == nil {
		return Entitlement{}, ErrNoEntitlement
	}
	ent, err := chk.Entitlement(ctx, c.InstanceID)
	if err != nil || ent.InstanceID != c.InstanceID || !ent.Active ||
		(!ent.PaidUntil.IsZero() && now.After(ent.PaidUntil)) {
		return Entitlement{}, ErrNoEntitlement
	}
	return ent, nil
}

// NilScope bounds Nil/support to one customer, one bot and one page,
// with scoped logs only. Token/key/other-customer extraction is denied.
type NilScope struct {
	InstanceID string
	BotKind    string
	Page       string
}

type NilRequest struct {
	InstanceID    string
	BotKind       string
	Page          string
	Field         string // summary|scoped_logs|settings_hint|token|secret|...
	Sensitive     bool
	HumanApproved bool
}

func (s NilScope) Authorize(r NilRequest) error {
	if s.InstanceID == "" || r.InstanceID != s.InstanceID ||
		r.BotKind != s.BotKind || !validToken(s.BotKind) || r.Page != s.Page {
		return ErrNilOutOfScope
	}
	switch strings.ToLower(r.Field) {
	case "summary", "scoped_logs", "settings_hint", "ticket_context":
	default:
		return ErrNilOutOfScope
	}
	if r.Sensitive && !r.HumanApproved {
		return ErrNeedsHumanOK
	}
	return nil
}
