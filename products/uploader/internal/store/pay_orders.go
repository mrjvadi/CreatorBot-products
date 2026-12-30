package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/pay"
)

// The uploader's side of the payment engine (payments.Orders without Paid,
// which is the payment service's): what an order costs, the bot's own payments
// row and what paying it grants. Every method runs in the engine's transaction.

// TopupTitle names a top-up wherever a payment's subject is shown.
func TopupTitle() string { return lang.Own.FA("value.topup_title") }

// OnRefund sets what runs inside every refund's transaction.
func (s *Store) OnRefund(f func(ctx context.Context, tx pgx.Tx, id, by int64) error) { s.onRefund = f }

// OrderDue says what is still to pay for the order named ref.
func (s *Store) OrderDue(ctx context.Context, tx pgx.Tx, ref string, user int64) (payments.Due, error) {
	o, err := pay.ParseOrder(ref)
	if err != nil {
		return payments.Due{}, payments.ErrClosed
	}
	subj := o.Subject
	if subj.Kind == pay.KindTopup {
		return payments.Due{Amount: subj.Amount, Currency: string(subj.Currency), Title: TopupTitle(), Topup: true}, nil
	}
	it, err := itemTx(ctx, tx, subj.Kind, subj.PlanID, subj.SeriesID, subj.CodeID)
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, ErrInvalid) {
		return payments.Due{}, payments.ErrClosed
	}
	if err != nil {
		return payments.Due{}, err
	}
	title, err := orderTitle(ctx, tx, subj)
	if err != nil {
		return payments.Due{}, err
	}
	due := payments.Due{Amount: it.price, Currency: string(it.currency), Title: title}
	if subj.DiscountID > 0 {
		due.Amount, err = s.discountedDue(ctx, tx, ref, user, subj.DiscountID, it)
	}
	return due, err
}

// discountedDue is the price with the code. An attempt of this order that
// already holds its use keeps the amount it was opened at.
func (s *Store) discountedDue(ctx context.Context, tx pgx.Tx, ref string, user int64, code int, it item) (int64, error) {
	var held int64
	err := tx.QueryRow(ctx, `select p.amount_minor from pay_details d join payments p on p.instance_id = d.instance_id and p.id = d.payment_id
		where d.order_ref = $1 and d.user_id = $2 and d.state in ('open', 'review', 'held') and p.status = 'pending'
		order by d.payment_id desc limit 1`, ref, user).Scan(&held)
	if err == nil {
		return held, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	q, err := s.lockCodeTx(ctx, tx, code, user, it, time.Now())
	if discount.IsRefusal(err) || err == nil && q.Pay <= 0 {
		return 0, payments.ErrClosed
	}
	return q.Pay, err
}

// orderTitle is what the payer and the gateway see.
func orderTitle(ctx context.Context, tx pgx.Tx, subj pay.Subject) (string, error) {
	var title string
	var err error
	switch subj.Kind {
	case pay.KindPlan:
		err = tx.QueryRow(ctx, `select title from sub_plans where id = $1`, subj.PlanID).Scan(&title)
	case pay.KindSeries:
		err = tx.QueryRow(ctx, `select title from series where id = $1`, subj.SeriesID).Scan(&title)
	default:
		err = tx.QueryRow(ctx, `select se.title || ' · ' || coalesce(c.title, '') from series se, codes c
			where se.id = $1 and c.id = $2`, subj.SeriesID, subj.CodeID).Scan(&title)
	}
	if r := []rune(title); len(r) > 200 {
		title = string(r[:200])
	}
	return title, err
}

// statusOf is the payments status of an engine state.
func statusOf(s payments.State) pay.Status {
	switch s {
	case payments.Paid:
		return pay.Confirmed
	case payments.Failed:
		return pay.Failed
	case payments.Rejected:
		return pay.Rejected
	case payments.Refunded:
		return pay.Refunded
	}
	return pay.Pending
}

// storedMethod is how a kind is written: a gateway the old CHECK does not list
// goes in as zibal with its real kind beside it (see migration 0031).
func storedMethod(kind string) (method, gateway string) {
	switch pay.Method(kind) {
	case pay.Zarinpal, pay.Zibal, pay.Card, pay.TONWal, pay.TRONWal, pay.Stars, pay.Grant:
		return kind, ""
	}
	return string(pay.Zibal), kind
}

// OrderRecord writes the payments row of an engine payment (was == "") or moves
// it from was to p.State; payments.ErrDecided when it is no longer there.
func (s *Store) OrderRecord(ctx context.Context, tx pgx.Tx, p payments.Payment, was payments.State) (int64, error) {
	if was == "" {
		return s.insertOrder(ctx, tx, p)
	}
	to := statusOf(p.State)
	var by, at any
	if to != pay.Pending {
		at = p.DecidedAt
		if p.DecidedBy != 0 {
			by = p.DecidedBy
		}
	}
	tag, err := tx.Exec(ctx, `
		update payments set status = $3, decided_by = $4, decided_at = $5,
		       external_ref = case when $6 <> '' then $6 else external_ref end,
		       tx_hash = case when method in ('ton', 'tron') and $6 <> '' then $6 else tx_hash end,
		       receipt_file_id = coalesce(nullif($7, ''), receipt_file_id),
		       receipt_kind = case when $7 <> '' then $8 else receipt_kind end,
		       code_lapsed = code_lapsed or $9
		 where id = $1 and status = $2`,
		p.ID, string(statusOf(was)), string(to), by, at, p.Reference, p.ReceiptFile, p.ReceiptKind, p.Lapsed)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, payments.ErrDecided
	}
	if to == pay.Failed || to == pay.Rejected {
		if err := s.discountCodes.Release(ctx, tx, paymentOrder(p.ID)); err != nil {
			return 0, err
		}
	}
	return p.ID, nil
}

// insertOrder opens the payments row, holding the discount code's use.
func (s *Store) insertOrder(ctx context.Context, tx pgx.Tx, p payments.Payment) (int64, error) {
	if p.Kind == payments.KindWallet {
		return 0, nil // the ledger row is its record
	}
	o, err := pay.ParseOrder(p.Order)
	if err != nil {
		return 0, payments.ErrClosed
	}
	subj := o.Subject
	var q discount.Quote
	if subj.DiscountID > 0 {
		it, err := itemTx(ctx, tx, subj.Kind, subj.PlanID, subj.SeriesID, subj.CodeID)
		if err != nil {
			return 0, err
		}
		if q, err = s.lockCodeTx(ctx, tx, subj.DiscountID, p.User, it, time.Now()); err != nil {
			return 0, err
		}
		if q.Pay != p.Price {
			return 0, fmt.Errorf("%w: the price changed", ErrInvalid)
		}
	}
	plan := subj.PlanID
	if subj.Kind != pay.KindPlan {
		if plan, err = systemPlanID(ctx, tx); err != nil {
			return 0, err
		}
	}
	method, gateway := storedMethod(p.Kind)
	var id int64
	if err := tx.QueryRow(ctx, `
		insert into payments (telegram_id, plan_id, method, gateway_kind, currency, amount_minor, for_code, kind, series_id,
		                      code_id, discount_minor, discount_code, status, decided_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, nullif($9::bigint, 0), nullif($10, ''), $11, $12, 'pending', null)
		returning id`, p.User, plan, method, gateway, p.Currency, p.Price, o.ForCode, string(subj.Kind), subj.SeriesID,
		subj.CodeID, q.Off, q.Code).Scan(&id); err != nil {
		return 0, err
	}
	if subj.DiscountID > 0 {
		err = s.discountCodes.Use(ctx, tx, paymentOrder(id), q.ID, p.User)
	}
	return id, err
}

// OrderSettle grants what the paid payment bought.
func (s *Store) OrderSettle(ctx context.Context, tx pgx.Tx, p payments.Payment) error {
	row, err := lockPayment(ctx, tx, p.ID)
	if err != nil {
		return err
	}
	return s.grantTx(ctx, tx, row, p.DecidedBy, p.DecidedAt)
}

// ClaimNotice says this caller is the one to tell the payer that the payment
// went through: true once per payment.
func (s *Store) ClaimNotice(ctx context.Context, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update payments set notified_at = now() where id = $1 and notified_at is null and status = 'confirmed'`, id)
	if err != nil {
		return false, wrap("claim payment notice", err)
	}
	return tag.RowsAffected() == 1, nil
}

// AuditDecision writes an admin's decision on a payment to the audit log.
func (s *Store) AuditDecision(ctx context.Context, by int64, action string, id int64) {
	s.auditCtx(ctx, by, action, itoa(id), "")
}
