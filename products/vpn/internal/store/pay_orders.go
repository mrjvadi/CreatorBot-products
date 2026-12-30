package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/wallet"
)

// The bot's side of the shared payment engine (kit/payments): its orders, its
// payments rows and its wallet stay, the engine decides when money is taken.

// MethodGateway is the row method of a provider the bot had none of its own
// for; gateway_kind names it.
const MethodGateway = "gateway"

// Box seals the providers' keys.
func (s *Store) Box() *secretbox.Box { return s.box }

// OnRefund is told inside a refund's transaction, so the engine's record
// follows the bot's.
func (s *Store) OnRefund(f func(ctx context.Context, tx pgx.Tx, payment, by int64) error) {
	s.refunded = f
}

// OrderRef is how the engine names an order.
func OrderRef(id int64) string { return strconv.FormatInt(id, 10) }

func orderID(ref string) (int64, error) {
	id, err := strconv.ParseInt(ref, 10, 64)
	if err != nil || id <= 0 {
		return 0, fmt.Errorf("%w: order %q", ErrInvalid, ref)
	}
	return id, nil
}

func (s *Store) lockOrder(ctx context.Context, tx pgx.Tx, ref string) (Order, error) {
	id, err := orderID(ref)
	if err != nil {
		return Order{}, err
	}
	return scanOrder(tx.QueryRow(ctx, `select `+orderCols+` from orders o where o.id = $1 for update of o`, id))
}

// OrderDue locks an order and says what is still to pay for it.
func (s *Store) OrderDue(ctx context.Context, tx pgx.Tx, ref string, user int64) (payments.Due, error) {
	o, err := s.lockOrder(ctx, tx, ref)
	if errors.Is(err, pgx.ErrNoRows) {
		return payments.Due{}, payments.ErrClosed
	}
	if err != nil {
		return payments.Due{}, err
	}
	if o.UserID != user || o.Status != OrderPending {
		return payments.Due{}, payments.ErrClosed
	}
	return payments.Due{Amount: o.Amount, Currency: o.Currency, Title: o.ProductTxt, Topup: o.Kind == KindTopup}, nil
}

// rowStatus is the payments status of an engine state. A payment the system
// closed reads as rejected; its order stays open, pay_details has the truth.
func rowStatus(st payments.State) string {
	switch st {
	case payments.Paid:
		return PayApproved
	case payments.Rejected, payments.Failed:
		return PayRejected
	case payments.Refunded:
		return PayRefunded
	}
	return PayPending
}

// rowMethod splits an engine kind into the row's method and gateway.
func rowMethod(kind string) (method, gateway string) {
	if slices.Contains([]string{MethodWallet, MethodCard, MethodStars}, kind) {
		return kind, ""
	}
	return MethodGateway, kind
}

// OrderRecord writes the payments row of an engine payment (was == "" adds
// it). A row no longer in was is payments.ErrDecided. A refused payment
// cancels its order.
func (s *Store) OrderRecord(ctx context.Context, tx pgx.Tx, p payments.Payment, was payments.State) (int64, error) {
	o, err := orderID(p.Order)
	if err != nil {
		return 0, err
	}
	if was == "" {
		method, gateway := rowMethod(p.Kind)
		var stars *int64
		if p.Kind == MethodStars {
			stars = &p.Asked
		}
		var id int64
		err := tx.QueryRow(ctx, `insert into payments (order_id, method, gateway_kind, status, amount_minor, currency, reference, stars, decided_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, case when $4 = 'pending' then null else now() end) returning id`,
			o, method, gateway, rowStatus(p.State), p.Price, p.Currency, p.Reference, stars).Scan(&id)
		return id, err
	}
	tag, err := tx.Exec(ctx, `update payments set status = $3, reference = coalesce(nullif($4, ''), reference),
			receipt_file_id = coalesce(nullif($5, ''), receipt_file_id), receipt_kind = coalesce(nullif($6, ''), receipt_kind),
			decided_by = nullif($7, 0::bigint), decided_at = case when $3 = 'pending' then null else now() end
		where id = $1 and status = $2`,
		p.ID, rowStatus(was), rowStatus(p.State), p.Reference, p.ReceiptFile, p.ReceiptKind, p.DecidedBy)
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, payments.ErrDecided
	}
	if p.State == payments.Rejected {
		return p.ID, s.setOrderStatus(ctx, tx, o, []string{OrderPending}, OrderCancelled)
	}
	return p.ID, nil
}

// OrderSettle is what money does to its order. A pending order moves to paid;
// a top-up, or an order that closed meanwhile, credits the wallet, so money is
// never lost; late says the second happened.
func (s *Store) OrderSettle(ctx context.Context, tx pgx.Tx, p payments.Payment) (late bool, err error) {
	o, err := s.lockOrder(ctx, tx, p.Order)
	if err != nil {
		return false, err
	}
	if o.Kind != KindTopup && o.Status == OrderPending {
		return false, s.setOrderStatus(ctx, tx, o.ID, []string{OrderPending}, OrderPaid)
	}
	if p.Kind == MethodWallet {
		return true, nil // the engine takes the debit back
	}
	if _, _, err := wallet.Apply(ctx, tx, wallet.Move{User: p.User, Currency: p.Currency, Delta: p.Price,
		Reason: wallet.ReasonTopup, PaymentID: p.ID, Actor: p.DecidedBy, Ref: fmt.Sprintf("order:%d", o.ID)}); err != nil {
		return false, err
	}
	if o.Kind == KindTopup {
		return false, s.setOrderStatus(ctx, tx, o.ID, []string{OrderPending}, OrderFulfilled)
	}
	return true, nil
}

// ClaimPaidNotice is true once per payment, for whoever announces and
// delivers it.
func (s *Store) ClaimPaidNotice(ctx context.Context, id int64) (bool, error) {
	tag, err := s.pool.Exec(ctx, `update payments set notified = true where id = $1 and not notified`, id)
	return tag.RowsAffected() == 1, wrap("claim payment notice", err)
}

// stale are the rows the engine has no record of, or an outdated one: made
// before it, or decided by the previous version after a rollback.
const stale = ` join orders o on o.instance_id = p.instance_id and o.id = p.order_id
	left join pay_details d on d.instance_id = p.instance_id and d.payment_id = p.id
	where p.id > $1 and (d.payment_id is null
		or p.status = 'approved' and d.state <> 'paid'
		or p.status = 'refunded' and d.state <> 'refunded'
		or p.status = 'rejected' and d.state not in ('rejected', 'failed')
		or p.status = 'pending' and d.state = 'open' and p.receipt_file_id is not null)
	order by p.id limit $2`

// LegacyPayments is the next batch of rows to hand to the engine, after the
// payment id `after`; an empty batch ends the walk.
func (s *Store) LegacyPayments(ctx context.Context, after int64, limit int) ([]payments.Imported, error) {
	rows, err := s.pool.Query(ctx, `select p.id, p.order_id, o.user_id, p.method, p.gateway_kind, p.status, p.amount_minor,
			p.currency, p.reference, coalesce(p.stars, 0), coalesce(p.receipt_file_id, ''), p.receipt_kind,
			coalesce(p.decided_by, 0), p.decided_at, p.created_at
		from payments p`+stale, after, limit)
	if err != nil {
		return nil, wrap("list earlier payments", err)
	}
	out, err := pgx.CollectRows(rows, scanImported)
	return out, wrap("list earlier payments", err)
}

func scanImported(r pgx.CollectableRow) (payments.Imported, error) {
	var p payments.Payment
	var order, stars int64
	var method, gateway, status string
	var decided *time.Time
	if err := r.Scan(&p.ID, &order, &p.User, &method, &gateway, &status, &p.Price, &p.Currency, &p.Reference, &stars,
		&p.ReceiptFile, &p.ReceiptKind, &p.DecidedBy, &decided, &p.CreatedAt); err != nil {
		return payments.Imported{}, err
	}
	p.Order, p.Kind, p.Asked, p.AskedCurrency = OrderRef(order), method, p.Price, p.Currency
	if method == MethodGateway {
		p.Kind = gateway
	}
	if method == MethodStars {
		p.Asked, p.AskedCurrency = stars, "XTR"
	}
	if decided != nil {
		p.DecidedAt = *decided
	}
	p.State = map[string]payments.State{PayApproved: payments.Paid, PayRejected: payments.Rejected, PayRefunded: payments.Refunded}[status]
	if p.State == "" {
		p.State = payments.Open
		if p.ReceiptFile != "" {
			p.State = payments.Review
		}
	}
	return payments.Imported{Payment: p}, nil
}

// PayError is an engine refusal as the store's callers know it.
func PayError(err error) error {
	for _, m := range []struct{ engine, store error }{
		{payments.ErrNotFound, ErrNotFound},
		{payments.ErrClosed, ErrConflict},
		{payments.ErrState, ErrConflict},
		{payments.ErrDecided, ErrConflict},
		{payments.ErrDuplicate, ErrConflict},
		{payments.ErrNotOffered, ErrInvalid},
		{payments.ErrInvalid, ErrInvalid},
	} {
		if errors.Is(err, m.engine) {
			return fmt.Errorf("%w: %w", m.store, err)
		}
	}
	return err
}
