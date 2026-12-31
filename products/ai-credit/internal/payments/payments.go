// Package payments is the boundary to kit/payments, the one shared
// payment module of the platform.
//
// Platform rule: every bot implements payments from the shared
// kit/payments code; no product builds its own payment implementation.
// This package therefore contains NO payment logic — only the port
// shape this product would call, mirroring kit/payments (Orders:
// Payable / Record / Settle / Paid; checkout via Choices / Open /
// PayFromWallet / StarsPaid ...).
//
// Why checkout is disabled in this build: the design document proposed
// selling credit packs to end users with an escrow split and an owner
// revenue share. The owner's current rule is that revenue is only the
// monthly bot rent (single/bulk) plus the free ads plan, and the
// platform must not intermediate other people's money (no escrow, no
// deposit, no settlement, no commission on others' sales). Until the
// owner decides otherwise, pack checkout stays off and credits come
// from the monthly allowance and daily quota only. See README.
package payments

import (
	"context"
	"errors"
)

// ErrCheckoutDisabled is returned by every checkout attempt in this
// build. It is a product decision, not a failure.
var ErrCheckoutDisabled = errors.New("payments: pack checkout disabled pending owner decision")

// Due mirrors kit/payments.Due: what an order still has to pay.
// The price is always read server-side from the order, never from
// callback data.
type Due struct {
	Amount   int64  // minor unit of Currency
	Currency string // IRT, TON, XTR ...
	Title    string
	Topup    bool
}

// Order is the product-side reference kit/payments settles against
// (its Orders interface). Order ids are product strings like
// "pack:<id>"; this product creates none while checkout is disabled.
type Order struct {
	ID         string
	UserID     int64
	InstanceID string
}

// Checkout is the subset of the kit/payments engine surface this
// product would call. The real implementation is kit/payments.Engine
// mounted as its README describes (schema, Config, payhttp routes,
// Tick loop); it is never reimplemented here.
type Checkout interface {
	// Open starts a checkout for an order and returns the choices
	// message data for the bot to render.
	Open(ctx context.Context, order Order) (Due, error)
}

// Disabled is the checkout of this build: present so call sites compile
// against the port, refusing every attempt with a clear reason.
type Disabled struct{}

func (Disabled) Open(context.Context, Order) (Due, error) {
	return Due{}, ErrCheckoutDisabled
}
