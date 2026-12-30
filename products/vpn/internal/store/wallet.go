package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/wallet"
)

// ErrInsufficient is a debit the wallet cannot cover.
var ErrInsufficient = wallet.ErrInsufficient

// MaxAdjustNote bounds an adjustment's reason.
const MaxAdjustNote = 300

// WalletBalance is the user's balance in one currency.
func (s *Store) WalletBalance(ctx context.Context, user int64, currency string) (int64, error) {
	return wallet.Balance(ctx, s.pool, user, currency)
}

// WalletBalances lists every non-zero balance.
func (s *Store) WalletBalances(ctx context.Context, user int64) (map[string]int64, error) {
	return wallet.Balances(ctx, s.pool, user)
}

// WalletLedger lists a user's ledger newest first.
func (s *Store) WalletLedger(ctx context.Context, user int64, currency string, before int64, limit int) ([]wallet.Row, error) {
	return wallet.Ledger(ctx, s.pool, user, currency, before, limit)
}

// WalletTotals is the balance and the ledger's sum: they must be equal.
func (s *Store) WalletTotals(ctx context.Context, user int64, currency string) (balance, ledgerSum int64, err error) {
	return wallet.Totals(ctx, s.pool, user, currency)
}

// AdjustWallet is an admin raising or lowering a balance by hand. The note is
// required; the ledger row and the audit line (V9) are written in one
// transaction with the change, so there is never a money move without its
// audit trail. Lowering below zero is ErrInsufficient.
func (s *Store) AdjustWallet(ctx context.Context, user int64, currency string, delta, by int64, note string) (ledgerID, after int64, err error) {
	note = strings.TrimSpace(note)
	switch {
	case delta == 0:
		return 0, 0, fmt.Errorf("%w: the amount is zero", ErrInvalid)
	case note == "" || len([]rune(note)) > MaxAdjustNote:
		return 0, 0, fmt.Errorf("%w: write why (up to %d characters)", ErrInvalid, MaxAdjustNote)
	case by == 0:
		return 0, 0, fmt.Errorf("%w: an adjustment needs an admin", ErrInvalid)
	}
	err = s.inTx(ctx, "adjust wallet", func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from users where telegram_id = $1)`, user).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		var err error
		ledgerID, after, err = wallet.Apply(ctx, tx, wallet.Move{User: user, Currency: currency, Delta: delta,
			Reason: wallet.ReasonAdminAdjust, Actor: by, Note: note})
		if err != nil {
			return err
		}
		return auditTx(ctx, tx, by, "wallet.adjust", fmt.Sprint(user), map[string]any{
			"currency": currency, "delta": delta, "note": note, "ledger": ledgerID})
	})
	if errors.Is(err, wallet.ErrInvalid) {
		err = fmt.Errorf("%w: %s", ErrInvalid, err.Error())
	}
	return ledgerID, after, err
}
