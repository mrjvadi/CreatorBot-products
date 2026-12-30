package store

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
)

// The codes and the invitations are kit's (kit/discount, kit/referral); the
// Store carries their methods and these are its names for them.
type (
	// Discount is a code an admin made.
	Discount = discount.Discount
	// Invited is one inviter's numbers.
	Invited = referral.Invited
	// ReferralFilter narrows Referrals.
	ReferralFilter = referral.Filter
)

// Why a discount code was refused.
var (
	ErrCodeUnknown  = discount.ErrUnknown
	ErrCodeUsedUp   = discount.ErrUsedUp
	ErrCodePerUser  = discount.ErrPerUser
	ErrCodeMinOrder = discount.ErrMinOrder
	ErrCodeNotHere  = discount.ErrNotHere
	ErrCodeTooMany  = discount.ErrTooMany
)

// Wrong discount codes allowed per customer inside the window.
const (
	MaxCodeTries  = discount.MaxTries
	CodeTryWindow = discount.TryWindow
)

// NormalizeCode is how a code is stored and compared.
func NormalizeCode(code string) string { return discount.NormalizeCode(code) }

// IsCodeRefusal reports an error that says the code itself was not accepted.
func IsCodeRefusal(err error) bool { return discount.IsRefusal(err) }

// LedgerKind is what a ledger row really is.
func LedgerKind(reason, ref string) string { return referral.LedgerKind(reason, ref) }

// The reference prefix and the kinds of an invitation reward in the ledger.
const (
	RefReferral            = referral.RefReward
	LedgerReferralReward   = referral.LedgerReward
	LedgerReferralReversal = referral.LedgerReversal
)

// releaseDiscount gives an order's use back inside tx.
func (s *Store) releaseDiscount(ctx context.Context, tx pgx.Tx, orderID int64) error {
	return s.Codes.Release(ctx, tx, orderID)
}
