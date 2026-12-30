package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// The wallet (0022): one balance per (user, currency) in minor units, never
// negative, and an append-only ledger with one row per change. Both are written
// in the same transaction, so a user's ledger always sums to their balance.
//
// A debit is a conditional UPDATE ("balance + delta >= 0"), not a read then a
// write: two purchases at once serialise on the row, and the second sees the
// first one's result, so the balance cannot be overdrawn (the lesson of the old
// vpn-bot DeductBalanceIfEnough).

// Ledger reasons.
const (
	ReasonTopup       = "topup"
	ReasonPurchase    = "purchase"
	ReasonRefund      = "refund"
	ReasonAdminAdjust = "admin_adjust"
	ReasonReversal    = "reversal"
)

// ErrInsufficientFunds is a debit the balance cannot cover.
var ErrInsufficientFunds = errors.New("the wallet balance is too low")

// walletMove is one change of a balance.
type walletMove struct {
	User      int64
	Currency  pay.Currency
	Delta     int64 // credit > 0, debit < 0
	Reason    string
	PaymentID int64
	Ref       string
	Actor     int64
	Note      string
}

// walletApplyTx changes the balance and writes the ledger row, in tx. It
// returns the ledger row's id and the balance after.
func walletApplyTx(ctx context.Context, tx pgx.Tx, m walletMove) (ledgerID, after int64, err error) {
	if m.Delta == 0 || !m.Currency.Valid() {
		return 0, 0, fmt.Errorf("%w: a wallet change needs an amount and a currency", ErrInvalid)
	}
	if m.Delta > 0 {
		err = tx.QueryRow(ctx, `
			insert into wallet_balances (telegram_id, currency, balance) values ($1, $2, $3)
			on conflict (instance_id, telegram_id, currency)
			do update set balance = wallet_balances.balance + $3, updated_at = now()
			returning balance`, m.User, string(m.Currency), m.Delta).Scan(&after)
	} else {
		err = tx.QueryRow(ctx, `
			update wallet_balances set balance = balance + $3, updated_at = now()
			 where telegram_id = $1 and currency = $2 and balance + $3 >= 0
			returning balance`, m.User, string(m.Currency), m.Delta).Scan(&after)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, 0, ErrInsufficientFunds
		}
	}
	if err != nil {
		return 0, 0, wrap("wallet balance", err)
	}
	var payArg, actor any
	if m.PaymentID != 0 {
		payArg = m.PaymentID
	}
	if m.Actor != 0 {
		actor = m.Actor
	}
	err = tx.QueryRow(ctx, `
		insert into wallet_ledger (telegram_id, currency, delta, balance_after, reason, payment_id, ref, actor, note)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9) returning id`,
		m.User, string(m.Currency), m.Delta, after, m.Reason, payArg, m.Ref, actor, m.Note).Scan(&ledgerID)
	if err != nil {
		return 0, 0, wrap("wallet ledger", err)
	}
	return ledgerID, after, nil
}

// WalletBalance is the user's balance in one currency (0 when they have none).
func (s *Store) WalletBalance(ctx context.Context, user int64, c pay.Currency) (int64, error) {
	var n int64
	err := s.pool.QueryRow(ctx, `select coalesce(sum(balance), 0) from wallet_balances where telegram_id = $1 and currency = $2`,
		user, string(c)).Scan(&n)
	return n, wrap("wallet balance", err)
}

// WalletBalances lists every non-zero balance of a user.
func (s *Store) WalletBalances(ctx context.Context, user int64) (map[pay.Currency]int64, error) {
	rows, err := s.pool.Query(ctx, `select currency, balance from wallet_balances where telegram_id = $1 and balance > 0`, user)
	if err != nil {
		return nil, wrap("wallet balances", err)
	}
	defer rows.Close()
	out := map[pay.Currency]int64{}
	for rows.Next() {
		var c string
		var n int64
		if err := rows.Scan(&c, &n); err != nil {
			return nil, wrap("wallet balances", err)
		}
		out[pay.Currency(c)] = n
	}
	return out, wrap("wallet balances", rows.Err())
}

// LedgerRow is one change of a balance.
type LedgerRow struct {
	ID           int64
	TelegramID   int64
	Currency     pay.Currency
	Delta        int64
	BalanceAfter int64
	Reason       string
	PaymentID    int64
	Ref          string
	Actor        int64
	Note         string
	At           time.Time
}

// WalletLedger lists a user's ledger newest first. before is a keyset cursor
// (ids below it; 0 = from the newest); currency "" means every currency.
func (s *Store) WalletLedger(ctx context.Context, user int64, c pay.Currency, before int64, limit int) ([]LedgerRow, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		select id, telegram_id, currency, delta, balance_after, reason, coalesce(payment_id, 0), ref, coalesce(actor, 0), note, created_at
		  from wallet_ledger
		 where telegram_id = $1 and ($2 = '' or currency = $2) and ($3::bigint = 0 or id < $3)
		 order by id desc limit $4`, user, string(c), before, limit)
	if err != nil {
		return nil, wrap("wallet ledger", err)
	}
	defer rows.Close()
	out := []LedgerRow{}
	for rows.Next() {
		var r LedgerRow
		var cur string
		if err := rows.Scan(&r.ID, &r.TelegramID, &cur, &r.Delta, &r.BalanceAfter, &r.Reason, &r.PaymentID, &r.Ref, &r.Actor, &r.Note, &r.At); err != nil {
			return nil, wrap("wallet ledger", err)
		}
		r.Currency = pay.Currency(cur)
		out = append(out, r)
	}
	return out, wrap("wallet ledger", rows.Err())
}

// WalletTotals is the sum of balances and of ledger deltas per currency: the
// two numbers that must be equal.
func (s *Store) WalletTotals(ctx context.Context, user int64, c pay.Currency) (balance, ledgerSum int64, err error) {
	err = s.pool.QueryRow(ctx, `
		select coalesce((select sum(balance) from wallet_balances where telegram_id = $1 and currency = $2), 0),
		       coalesce((select sum(delta) from wallet_ledger where telegram_id = $1 and currency = $2), 0)`,
		user, string(c)).Scan(&balance, &ledgerSum)
	return balance, ledgerSum, wrap("wallet totals", err)
}

// MaxAdjustNote bounds an adjustment's reason.
const MaxAdjustNote = 300

// AdjustWallet is an admin raising or lowering a balance by hand. The note is
// required and recorded with the admin on the ledger row and in the audit log.
// Lowering below zero is ErrInsufficientFunds.
func (s *Store) AdjustWallet(ctx context.Context, user int64, c pay.Currency, delta, by int64, note string) (ledgerID, after int64, rerr error) {
	note = strings.TrimSpace(note)
	switch {
	case delta == 0:
		return 0, 0, fmt.Errorf("%w: the amount is zero", ErrInvalid)
	case note == "" || len([]rune(note)) > MaxAdjustNote:
		return 0, 0, fmt.Errorf("%w: write why (up to %d characters)", ErrInvalid, MaxAdjustNote)
	case by == 0:
		return 0, 0, fmt.Errorf("%w: an adjustment needs an admin", ErrInvalid)
	}
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, by, "wallet.adjust", itoa(user), fmt.Sprintf("%s %+d: %s", c, delta, note))
		}
	}()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, 0, wrap("adjust wallet", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	ledgerID, after, err = walletApplyTx(ctx, tx, walletMove{User: user, Currency: c, Delta: delta, Reason: ReasonAdminAdjust, Actor: by, Note: note})
	if err != nil {
		return 0, 0, err
	}
	return ledgerID, after, wrap("adjust wallet", tx.Commit(ctx))
}

// WalletPurchase is something bought from the balance: a plan, a series or an
// episode. The price is read from the database inside the transaction.
type WalletPurchase struct {
	User     int64
	Kind     pay.Kind // plan, series or episode
	PlanID   int64
	SeriesID int64
	CodeID   string
	// DiscountID is the discount code to apply, 0 for none.
	DiscountID int
}

// WalletReceipt is the result of a purchase from the balance.
type WalletReceipt struct {
	LedgerID int64 // 0 when a code made it free
	Amount   int64
	Currency pay.Currency
	Balance  int64 // after
}

// PayWithWallet buys the item from the balance in one transaction: the price is
// read, the code (if any) is checked and its use taken, the balance is debited
// with a conditional UPDATE, and the access is granted. A balance that cannot
// cover it is ErrInsufficientFunds and nothing changes; buying what the user
// already owns (a series they hold) is ErrConflict, so a double click never
// charges twice. A code that leaves nothing to pay grants without a debit.
func (s *Store) PayWithWallet(ctx context.Context, w WalletPurchase, now time.Time) (WalletReceipt, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return WalletReceipt{}, wrap("pay with wallet", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rc, err := s.payWalletTx(ctx, tx, w, now)
	switch {
	case discount.IsRefusal(err), errors.Is(err, ErrInsufficientFunds), errors.Is(err, ErrInvalid), errors.Is(err, ErrConflict):
		return WalletReceipt{}, err
	case errors.Is(err, errAlreadyOwned):
		return WalletReceipt{}, ErrConflict
	case err != nil:
		return WalletReceipt{}, wrap("pay with wallet", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return WalletReceipt{}, wrap("pay with wallet", err)
	}
	return rc, nil
}

func (s *Store) payWalletTx(ctx context.Context, tx pgx.Tx, w WalletPurchase, now time.Time) (WalletReceipt, error) {
	it, err := itemTx(ctx, tx, w.Kind, w.PlanID, w.SeriesID, w.CodeID)
	if err != nil {
		return WalletReceipt{}, err
	}
	episode := ""
	if w.Kind == pay.KindEpisode {
		episode = w.CodeID
	}
	if w.Kind != pay.KindPlan {
		// Holding it already is a conflict BEFORE any money moves.
		var held bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from series_entitlements
			where telegram_id = $1 and series_id = $2 and (code_id is null or code_id = nullif($3, '')))`, w.User, w.SeriesID, w.CodeID).Scan(&held); err != nil {
			return WalletReceipt{}, err
		}
		if held {
			return WalletReceipt{}, ErrConflict
		}
	}
	amount := it.price
	var q discount.Quote
	if w.DiscountID > 0 {
		if q, err = s.lockCodeTx(ctx, tx, w.DiscountID, w.User, it, now); err != nil {
			return WalletReceipt{}, err
		}
		amount = q.Pay
	}
	if amount == 0 {
		subj := pay.Subject{Kind: w.Kind, PlanID: w.PlanID, SeriesID: w.SeriesID, CodeID: episode}
		if err := s.claimFreeTx(ctx, tx, w.User, subj, it.currency, q, now); err != nil {
			return WalletReceipt{}, err
		}
		var balance int64
		err := tx.QueryRow(ctx, `select coalesce(sum(balance), 0) from wallet_balances where telegram_id = $1 and currency = $2`,
			w.User, string(it.currency)).Scan(&balance)
		return WalletReceipt{Currency: it.currency, Balance: balance}, err
	}
	ledger, after, err := walletApplyTx(ctx, tx, walletMove{User: w.User, Currency: it.currency, Delta: -amount, Reason: ReasonPurchase, Ref: it.ref})
	if err != nil {
		return WalletReceipt{}, err
	}
	if w.Kind == pay.KindPlan {
		err = grantPlanTx(ctx, tx, w.User, w.PlanID, now)
	} else {
		err = grantSeriesTx(ctx, tx, w.User, w.SeriesID, episode, 0, ledger)
	}
	if err != nil {
		return WalletReceipt{}, err
	}
	if w.DiscountID > 0 {
		if err := s.discountCodes.Use(ctx, tx, walletOrder(ledger), q.ID, w.User); err != nil {
			return WalletReceipt{}, err
		}
	}
	buy := referral.Purchase{Order: walletOrder(ledger), Buyer: w.User, Paid: amount, Currency: string(it.currency)}
	return WalletReceipt{LedgerID: ledger, Amount: amount, Currency: it.currency, Balance: after}, s.Reward(ctx, tx, buy)
}
