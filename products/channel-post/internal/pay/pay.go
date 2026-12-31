// Package pay is this product's only door to money, and it is read-only.
//
// Rules (platform-wide, non-negotiable):
//   - The subscription (single/bulk, monthly) is sold in the customer
//     console; this product only reads the resulting plan and enforces caps.
//   - Balances live in botpay. This product never writes a balance, never
//     holds escrow, never settles or takes commission from other people's
//     money. Income = subscription + the free tier's platform ads.
//   - Any in-bot payment a future version needs MUST go through the shared
//     kit/payments engine (products/kit/payments: payments.New(Config{...}),
//     Engine.Choices/Open/PayFromWallet/...). No payment implementation is
//     written in this product; only its interface would be called.
package pay

import (
	"context"
	"fmt"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// PlanInfo is the subscription state the platform reports for an instance.
type PlanInfo struct {
	Plan      domain.Plan `json:"plan"`
	ExpiresAt *time.Time  `json:"expires_at,omitempty"`
}

// Gateway reads plan/balance state. It has no mutating method on purpose.
type Gateway interface {
	Plan(ctx context.Context, instanceID string) (PlanInfo, error)
	// BalanceTON is display-only (nanoTON). The authoritative amount is
	// whatever botpay recorded; conversion to toman/dollar is display-only.
	BalanceTON(ctx context.Context, instanceID string) (int64, error)
}

// BusGateway implements Gateway over NATS (pay.balance + plan lookup).
type BusGateway struct{ Bus bus.Bus }

// Plan asks the platform for the instance's plan. Any failure is returned
// as an error so callers fail closed (treat as free / refuse), never as a
// silently upgraded plan.
func (g BusGateway) Plan(ctx context.Context, instanceID string) (PlanInfo, error) {
	var out PlanInfo
	err := g.Bus.Request(ctx, "pay.plan", map[string]any{"instance_id": instanceID}, &out)
	if err != nil {
		return PlanInfo{Plan: domain.PlanFree}, fmt.Errorf("pay: plan lookup: %w", err)
	}
	if out.Plan == "" {
		out.Plan = domain.PlanFree
	}
	return out, nil
}

// BalanceTON reads the wallet balance from botpay for display.
func (g BusGateway) BalanceTON(ctx context.Context, instanceID string) (int64, error) {
	var out struct {
		BalanceNanoTON int64 `json:"balance_nano_ton"`
	}
	err := g.Bus.Request(ctx, bus.SubjectPayBalance, map[string]any{"instance_id": instanceID}, &out)
	if err != nil {
		return 0, fmt.Errorf("pay: balance: %w", err)
	}
	return out.BalanceNanoTON, nil
}

// StaticGateway is a fixed-plan gateway for tests and local demo runs.
type StaticGateway struct {
	Info    PlanInfo
	Balance int64
	Err     error // when set, every call fails (fail-closed tests)
}

// Plan returns the fixed plan.
func (g StaticGateway) Plan(context.Context, string) (PlanInfo, error) {
	if g.Err != nil {
		return PlanInfo{Plan: domain.PlanFree}, g.Err
	}
	return g.Info, nil
}

// BalanceTON returns the fixed balance.
func (g StaticGateway) BalanceTON(context.Context, string) (int64, error) {
	if g.Err != nil {
		return 0, g.Err
	}
	return g.Balance, nil
}
