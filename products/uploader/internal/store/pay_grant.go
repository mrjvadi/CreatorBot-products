package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/referral"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// ErrNotPending is returned when a decision targets a payment that was
// already decided the other way.
var ErrNotPending = fmt.Errorf("the payment is no longer pending: %w", ErrConflict)

func (s *Store) confirmTx(ctx context.Context, tx pgx.Tx, p Payment, by int64, ref string, now time.Time) error {
	var byArg any
	if by != 0 {
		byArg = by
	}
	if _, err := tx.Exec(ctx, `
		update payments set status='confirmed', decided_by=$2, decided_at=$3,
		       external_ref = case when $4 <> '' then $4 else external_ref end
		 where id = $1`, p.ID, byArg, now, ref); err != nil {
		return err
	}
	return s.grantTx(ctx, tx, p, by, now)
}

// grantTx does what a paid payment buys: the discount use, the referral reward
// and the access or the wallet credit.
func (s *Store) grantTx(ctx context.Context, tx pgx.Tx, p Payment, by int64, now time.Time) error {
	// money that arrived after the code was freed takes its use back, limit or
	// not: the payer was shown this amount
	if p.CodeLapsed {
		if err := s.discountCodes.Retake(ctx, tx, paymentOrder(p.ID)); err != nil {
			return err
		}
	}
	// a purchase, not money put into the wallet or a plan given by hand
	if p.Kind != pay.KindTopup && p.Method != pay.Grant && p.AmountMinor > 0 {
		if err := s.Reward(ctx, tx, referral.Purchase{Order: paymentOrder(p.ID), Buyer: p.TelegramID, Paid: p.AmountMinor, Currency: string(p.Currency)}); err != nil {
			return err
		}
	}
	switch p.Kind {
	case pay.KindTopup:
		_, _, err := walletApplyTx(ctx, tx, walletMove{User: p.TelegramID, Currency: p.Currency, Delta: p.AmountMinor,
			Reason: ReasonTopup, PaymentID: p.ID, Actor: by})
		return err
	case pay.KindSeries, pay.KindEpisode:
		return grantSeriesTx(ctx, tx, p.TelegramID, p.SeriesID, p.CodeID, p.ID, 0)
	}
	return grantPlanTx(ctx, tx, p.TelegramID, p.PlanID, now)
}

// grantPlanTx adds a plan's days to the user's subscription. A lifetime plan
// (or an already-lifetime subscription) ends at pay.Forever and never gets days
// added to it: that would overflow, and "for ever" does not grow.
func grantPlanTx(ctx context.Context, tx pgx.Tx, user, planID int64, now time.Time) error {
	var days int
	var lifetime bool
	if err := tx.QueryRow(ctx, `select duration_days, lifetime from sub_plans where id = $1`, planID).Scan(&days, &lifetime); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `
		insert into subscriptions (telegram_id, plan_id, starts_at, expires_at)
		values ($1, $2, $3::timestamptz, case when $5 then $6::timestamptz else $3::timestamptz + make_interval(days => $4) end)
		on conflict (instance_id, telegram_id, plan_id) do update set
		    starts_at  = case when subscriptions.expires_at > $3::timestamptz then subscriptions.starts_at else $3::timestamptz end,
		    expires_at = case
		        when $5 or subscriptions.expires_at >= $6::timestamptz then $6::timestamptz
		        else greatest(subscriptions.expires_at, $3::timestamptz) + make_interval(days => $4) end`,
		user, planID, now, days, lifetime, pay.Forever)
	return err
}

// RefundPayment marks a confirmed payment refunded and takes what it granted
// back: a plan's days off the subscription (deleting it when nothing is left),
// a series or episode off the buyer, a top-up out of the wallet. Idempotent.
func (s *Store) RefundPayment(ctx context.Context, id, by int64, now time.Time) (Payment, bool, error) {
	return s.refund(ctx, id, by, now, false)
}

// RefundPaymentToWallet is RefundPayment, and the amount paid goes back into
// the buyer's wallet (a ledger row of reason refund). A top-up cannot be
// refunded to the wallet it filled.
func (s *Store) RefundPaymentToWallet(ctx context.Context, id, by int64, now time.Time) (Payment, bool, error) {
	return s.refund(ctx, id, by, now, true)
}

func (s *Store) refund(ctx context.Context, id, by int64, now time.Time, toWallet bool) (rp Payment, rok bool, rerr error) {
	defer func() {
		if rerr == nil && rok {
			s.auditCtx(ctx, 0, "payment.refund", itoa(id), map[bool]string{true: "to wallet"}[toWallet])
		}
	}()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Payment{}, false, wrap("refund payment", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	p, err := lockPayment(ctx, tx, id)
	if err != nil {
		return Payment{}, false, wrap("refund payment", err)
	}
	if p.Status == pay.Refunded {
		return p, false, nil
	}
	if !pay.CanMove(p.Status, pay.Refunded) {
		return p, false, fmt.Errorf("only a confirmed payment can be refunded: %w", ErrInvalid)
	}
	if toWallet && (p.Kind == pay.KindTopup || p.Method == pay.Grant) {
		return p, false, fmt.Errorf("this payment cannot be refunded to the wallet: %w", ErrInvalid)
	}
	if _, err := tx.Exec(ctx, `update payments set status='refunded', decided_by=$2, decided_at=$3 where id=$1`, id, by, now); err != nil {
		return Payment{}, false, wrap("refund payment", err)
	}
	if err := revokeTx(ctx, tx, p, now); err != nil {
		return Payment{}, false, err
	}
	if err := s.discountCodes.Release(ctx, tx, paymentOrder(id)); err != nil {
		return Payment{}, false, wrap("refund payment", err)
	}
	if err := s.Reverse(ctx, tx, paymentOrder(id)); err != nil {
		return Payment{}, false, wrap("refund payment", err)
	}
	if toWallet {
		if _, _, err := walletApplyTx(ctx, tx, walletMove{User: p.TelegramID, Currency: p.Currency, Delta: p.AmountMinor,
			Reason: ReasonRefund, PaymentID: p.ID, Actor: by, Ref: refOf(p)}); err != nil {
			return Payment{}, false, wrap("refund payment", err)
		}
	}
	if s.onRefund != nil {
		if err := s.onRefund(ctx, tx, id, by); err != nil {
			return Payment{}, false, wrap("refund payment", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Payment{}, false, wrap("refund payment", err)
	}
	out, err := s.Payment(ctx, id)
	return out, true, err
}

// refOf is the ledger reference of what a payment bought.
func refOf(p Payment) string {
	switch p.Kind {
	case pay.KindSeries:
		return "series:" + itoa(p.SeriesID)
	case pay.KindEpisode:
		return "episode:" + p.CodeID
	case pay.KindPlan:
		return "plan:" + itoa(p.PlanID)
	}
	return ""
}

// revokeTx takes back what a confirmed payment granted.
func revokeTx(ctx context.Context, tx pgx.Tx, p Payment, now time.Time) error {
	switch p.Kind {
	case pay.KindTopup:
		// The credit comes out again, if it is still there. A balance that was
		// already spent cannot go negative: the refund is refused.
		if _, _, err := walletApplyTx(ctx, tx, walletMove{User: p.TelegramID, Currency: p.Currency, Delta: -p.AmountMinor,
			Reason: ReasonReversal, PaymentID: p.ID}); err != nil {
			if errors.Is(err, ErrInsufficientFunds) {
				return fmt.Errorf("the top-up was already spent: %w", ErrInvalid)
			}
			return wrap("refund payment", err)
		}
		return nil
	case pay.KindSeries, pay.KindEpisode:
		_, err := tx.Exec(ctx, `delete from series_entitlements where payment_id = $1`, p.ID)
		return wrap("refund payment", err)
	}
	var days int
	var lifetime bool
	if err := tx.QueryRow(ctx, `select duration_days, lifetime from sub_plans where id=$1`, p.PlanID).Scan(&days, &lifetime); err != nil {
		return wrap("refund payment", err)
	}
	// Days come off a dated subscription; a lifetime one has none to take back,
	// so refunding a lifetime plan removes the subscription, and a dated refund
	// leaves a lifetime subscription alone.
	if lifetime {
		if _, err := tx.Exec(ctx, `delete from subscriptions where telegram_id=$1 and plan_id=$2`, p.TelegramID, p.PlanID); err != nil {
			return wrap("refund payment", err)
		}
	} else if _, err := tx.Exec(ctx, `update subscriptions set expires_at = expires_at - make_interval(days => $3)
		where telegram_id=$1 and plan_id=$2 and expires_at < $4::timestamptz`, p.TelegramID, p.PlanID, days, pay.Forever); err != nil {
		return wrap("refund payment", err)
	}
	_, err := tx.Exec(ctx, `delete from subscriptions where telegram_id=$1 and plan_id=$2 and expires_at <= $3`, p.TelegramID, p.PlanID, now)
	return wrap("refund payment", err)
}

// GrantPlan gives a user a plan by hand (an admin's decision), recorded as a
// confirmed 'grant' payment so it shows up in the history.
func (s *Store) GrantPlan(ctx context.Context, user, planID, by int64, now time.Time) (Payment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Payment{}, wrap("grant plan", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int64
	if err := tx.QueryRow(ctx, `
		insert into payments (telegram_id, plan_id, method, currency, amount_minor)
		select $1, id, 'grant', currency, 0 from sub_plans where id = $2 returning id`, user, planID).Scan(&id); err != nil {
		return Payment{}, wrap("grant plan", err)
	}
	p, err := lockPayment(ctx, tx, id)
	if err != nil {
		return Payment{}, wrap("grant plan", err)
	}
	if err := s.confirmTx(ctx, tx, p, by, "", now); err != nil {
		return Payment{}, wrap("grant plan", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return Payment{}, wrap("grant plan", err)
	}
	return s.Payment(ctx, id)
}

// ── subscriptions ──────────────────────────────────────────────────────────
