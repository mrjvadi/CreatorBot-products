// Package payments is ONLY the call-site interface to the platform's
// shared payment module (kit/payments, backed by botpay).
//
// Platform law: every bot implements payments from the one shared module;
// no product builds its own payment logic, holds a balance, or touches
// money. So this package contains no charging, wallet, card, gateway,
// escrow, deposit, settlement or commission code — just the narrow
// interface the downloader calls, mirroring the kit/payments engine's
// bot-side surface (Open / PayFromWallet / Check in kit/payments README),
// plus a fake for tests/local runs.
//
// Revenue model: monthly subscription only. The owner buys the bot from
// the platform (single or bulk) and end users buy Pro/VIP inside the bot;
// both are charged by botpay through kit/payments. The free bot earns via
// platform ads (internal/ads), never by holding users' money.
package payments

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ErrInsufficient / ErrDeclined are the user-visible failure kinds. Any
// other error is treated as "payment failed, nothing charged" (fail
// closed: no subscription is granted without a confirmed receipt).
var (
	ErrInsufficient = errors.New("insufficient wallet balance")
	ErrDeclined     = errors.New("payment declined")
	ErrUnavailable  = errors.New("payment module unavailable")
)

// Charge is one subscription purchase ask. AmountMilliTON is quoted by the
// server from its own price table — never taken from callback data.
// Ref is the idempotency key: the same Ref can never charge twice.
type Charge struct {
	InstanceID     string
	UserID         int64
	Order          string // e.g. "sub:pro:1" (product-side order string)
	AmountMilliTON int64
	Months         int
	Ref            string
}

// Receipt is the confirmed result from kit/payments/botpay.
type Receipt struct {
	ID             string
	Ref            string
	AmountMilliTON int64
}

// Checkout is the shared-module surface this product calls.
// Production wiring: an adapter over kit/payments.Engine
// (PayFromWallet/Check) whose money side is botpay.
type Checkout interface {
	// ChargeWallet charges the user's platform wallet via kit/payments.
	// It must be idempotent on Charge.Ref.
	ChargeWallet(ctx context.Context, c Charge) (Receipt, error)
}

// Fake is a deterministic in-memory Checkout for tests/local demo. It
// models idempotency and insufficient balance; it is not a payment
// implementation and must never be wired in production.
type Fake struct {
	mu       sync.Mutex
	Balances map[int64]int64 // userID -> milli-TON (test fixture only)
	byRef    map[string]Receipt
	Charges  int // successful unique charges
}

// NewFake builds a fake with the given test balances.
func NewFake(balances map[int64]int64) *Fake {
	if balances == nil {
		balances = map[int64]int64{}
	}
	return &Fake{Balances: balances, byRef: map[string]Receipt{}}
}

// ChargeWallet implements Checkout.
func (f *Fake) ChargeWallet(_ context.Context, c Charge) (Receipt, error) {
	if c.InstanceID == "" || c.UserID == 0 || c.AmountMilliTON <= 0 || c.Ref == "" {
		return Receipt{}, ErrDeclined
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if r, ok := f.byRef[c.Ref]; ok {
		return r, nil // idempotent replay: no second charge
	}
	if f.Balances[c.UserID] < c.AmountMilliTON {
		return Receipt{}, ErrInsufficient
	}
	f.Balances[c.UserID] -= c.AmountMilliTON
	f.Charges++
	r := Receipt{ID: fmt.Sprintf("rcpt-%d", f.Charges), Ref: c.Ref,
		AmountMilliTON: c.AmountMilliTON}
	f.byRef[c.Ref] = r
	return r, nil
}
