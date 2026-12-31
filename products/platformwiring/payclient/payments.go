// Package payments is the shared kit/payments + botpay contract every
// product bot adapts to. It contains NO payment implementation and NO
// balance: money for in-bot sales goes directly to the seller/owner via
// the shared engine; the platform subscription is read from botpay/wallet
// (TON; card-to-card exists only inside botpay). The owner is never a
// money intermediary: no escrow, deposit, settlement or commission here.
package payclient

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

var (
	ErrInstanceMismatch = errors.New("kit/payments: instance_id does not match credential")
	ErrInvalidCheckout  = errors.New("kit/payments: invalid checkout")
	ErrNotConfigured    = errors.New("kit/payments: engine not configured (fail-closed)")
)

// Credential is the per-instance identity issued by the platform. The
// instance_id for every call comes from here, never from user input.
type Credential struct {
	InstanceID string
	Product    string
}

func (c Credential) Validate() error {
	if strings.TrimSpace(c.InstanceID) == "" || strings.TrimSpace(c.Product) == "" {
		return ErrNotConfigured
	}
	return nil
}

// CheckoutRequest is handed to the shared kit/payments engine. The engine
// owns methods, receipts and review; funds land with the seller directly.
type CheckoutRequest struct {
	InstanceID     string // must equal Credential.InstanceID
	OrderRef       string
	BuyerID        int64
	AmountMinor    int64
	Currency       string
	Title          string
	IdempotencyKey string // scoped to instance+order by the engine
	ExpiresAt      time.Time
}

func (r CheckoutRequest) Validate(cred Credential) error {
	if err := cred.Validate(); err != nil {
		return err
	}
	if r.InstanceID != cred.InstanceID {
		return ErrInstanceMismatch
	}
	if r.OrderRef == "" || r.BuyerID == 0 || r.AmountMinor <= 0 ||
		len(r.Currency) != 3 || r.IdempotencyKey == "" {
		return fmt.Errorf("%w: order/buyer/amount/currency/idempotency required", ErrInvalidCheckout)
	}
	return nil
}

// Engine is the shared kit/payments surface. Production transport is the
// platform engine over NATS; a nil engine fails closed (see Client).
type Engine interface {
	OpenCheckout(ctx context.Context, req CheckoutRequest) (checkoutRef string, err error)
	CheckPaid(ctx context.Context, instanceID, checkoutRef string) (paid bool, err error)
	Refund(ctx context.Context, instanceID, orderRef, checkoutRef, reason string) error
}

// Plan is the botpay subscription state for one instance (read-only here).
type Plan struct {
	Tier      string // free | pro | business (product caps map from this)
	Active    bool
	ExpiresAt *time.Time
}

// Entitlement reads the platform subscription from botpay/wallet.
// Any error must fail closed to free/refuse, never to a paid plan.
type Entitlement interface {
	Plan(ctx context.Context, instanceID string) (Plan, error)
}

// Client binds a credential to the shared engine + entitlement so a bot
// cannot address another instance even if it passes a forged id.
type Client struct {
	Cred        Credential
	Engine      Engine      // nil = fail-closed
	Entitlement Entitlement // nil = fail-closed to free
}

func (c Client) OpenCheckout(ctx context.Context, req CheckoutRequest) (string, error) {
	if err := req.Validate(c.Cred); err != nil {
		return "", err
	}
	if c.Engine == nil {
		return "", ErrNotConfigured
	}
	return c.Engine.OpenCheckout(ctx, req)
}

func (c Client) CheckPaid(ctx context.Context, checkoutRef string) (bool, error) {
	if err := c.Cred.Validate(); err != nil || checkoutRef == "" {
		return false, ErrNotConfigured
	}
	if c.Engine == nil {
		return false, ErrNotConfigured
	}
	return c.Engine.CheckPaid(ctx, c.Cred.InstanceID, checkoutRef)
}

// PlanOrFree is the fail-closed entitlement read: error/nil/expired paid
// plan all resolve to an active free tier, so a paying customer with a
// valid botpay plan gets paid caps and nobody gets paid caps on error.
func (c Client) PlanOrFree(ctx context.Context, now time.Time) Plan {
	free := Plan{Tier: "free", Active: true}
	if c.Entitlement == nil || c.Cred.Validate() != nil {
		return free
	}
	p, err := c.Entitlement.Plan(ctx, c.Cred.InstanceID)
	if err != nil || p.Tier == "" || !p.Active {
		return free
	}
	if p.Tier != "free" && p.ExpiresAt != nil && !p.ExpiresAt.After(now) {
		return free
	}
	return p
}
