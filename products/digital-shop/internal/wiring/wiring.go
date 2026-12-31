// Package wiring binds this bot to the one shared
// platformwiring/botwire contract. Only BotKind is bot-specific; the
// credential, envelope, entitlement and Nil-scope mechanisms are
// shared and fail-closed. A credential for another bot kind is refused.
package wiring

import (
	"context"
	"time"

	"github.com/mrjvadi/products/platformwiring/botwire"
)

const BotKind = "digital_shop"

var (
	ErrBadCredential = botwire.ErrBadCredential
	ErrNoEntitlement = botwire.ErrNoEntitlement
	ErrBadEnvelope   = botwire.ErrBadEnvelope
	ErrNilOutOfScope = botwire.ErrNilOutOfScope
	ErrNeedsHumanOK  = botwire.ErrNeedsHumanOK
)

type Credential = botwire.Credential
type Envelope = botwire.Envelope
type Entitlement = botwire.Entitlement
type EntitlementChecker = botwire.EntitlementChecker
type NilScope = botwire.NilScope
type NilRequest = botwire.NilRequest

func bind(c Credential) (Credential, error) {
	if c.BotKind == "" {
		c.BotKind = BotKind
	}
	if c.BotKind != BotKind {
		return Credential{}, ErrBadCredential
	}
	return c, nil
}

func Subject(c Credential, verb string) (string, error) {
	c, err := bind(c)
	if err != nil {
		return "", err
	}
	return botwire.Subject(c, verb)
}

func NewEnvelope(c Credential, key []byte, verb, eventID string, payload any, now time.Time) (Envelope, error) {
	c, err := bind(c)
	if err != nil {
		return Envelope{}, err
	}
	return botwire.NewEnvelope(c, key, verb, eventID, payload, now)
}

func Verify(c Credential, key []byte, e Envelope, now time.Time) error {
	c, err := bind(c)
	if err != nil {
		return ErrBadEnvelope
	}
	return botwire.Verify(c, key, e, now)
}

func RequireEntitlement(ctx context.Context, chk EntitlementChecker, c Credential, now time.Time) (Entitlement, error) {
	c, err := bind(c)
	if err != nil {
		return Entitlement{}, ErrNoEntitlement
	}
	return botwire.RequireEntitlement(ctx, chk, c, now)
}
