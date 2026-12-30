package store

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/discount"
)

// DiscountOrder replaces a pending buy or renew order by one that carries the
// code: the old order is cancelled, the new one is created at the discounted
// price and the code's use is reserved, all in one transaction. The customer's
// own earlier unpaid orders holding the same code are dropped first, so an
// abandoned attempt does not use up their allowance. now decides expiry.
func (s *Store) DiscountOrder(ctx context.Context, orderID, user int64, code string, now time.Time) (Order, error) {
	var newID int64
	err := s.inTx(ctx, "discount order", func(tx pgx.Tx) error {
		o, err := lockForCode(ctx, tx, orderID, user)
		if err != nil {
			return err
		}
		if err := s.dropHeld(ctx, tx, user, NormalizeCode(code), orderID); err != nil {
			return err
		}
		q, err := s.Lock(ctx, tx, discount.Ref{Code: code}, discount.Order{User: o.UserID, Base: o.BaseAmount, Currency: o.Currency}, now)
		if err != nil {
			return err
		}
		if newID, err = s.insertDiscounted(ctx, tx, o, q); err != nil {
			return err
		}
		return s.setOrderStatus(ctx, tx, orderID, []string{OrderPending}, OrderCancelled)
	})
	if err != nil {
		return Order{}, err
	}
	return s.Order(ctx, newID)
}

// lockForCode locks an order that may still take a code.
func lockForCode(ctx context.Context, tx pgx.Tx, orderID, user int64) (Order, error) {
	o, err := scanOrder(tx.QueryRow(ctx, `select `+orderCols+` from orders o where o.id = $1 for update of o`, orderID))
	if err != nil {
		return Order{}, err
	}
	if o.UserID != user || o.Status != OrderPending {
		return Order{}, fmt.Errorf("%w: the order is not open", ErrConflict)
	}
	if (o.Kind != KindBuy && o.Kind != KindRenew) || o.DiscountCode != "" {
		return Order{}, ErrCodeNotHere
	}
	paying, err := hasReceipt(ctx, tx, orderID)
	if err != nil {
		return Order{}, err
	}
	if paying {
		return Order{}, fmt.Errorf("%w: a receipt is waiting for this order", ErrConflict)
	}
	return o, nil
}

func (s *Store) insertDiscounted(ctx context.Context, tx pgx.Tx, o Order, q discount.Quote) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, `insert into orders (user_id, kind, idempotency_key, amount_minor, currency, product_id, service_id,
			detail, base_minor, discount_minor, discount_code_id, discount_code)
		select user_id, kind, $2, $3, currency, product_id, service_id, detail, $4, $5, $6, $7 from orders where id = $1 returning id`,
		o.ID, "dc:"+strconv.FormatInt(o.ID, 10)+":"+strconv.Itoa(q.ID), q.Pay, o.BaseAmount, q.Off, q.ID, q.Code).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, s.Use(ctx, tx, id, q.ID, o.UserID)
}

func hasReceipt(ctx context.Context, tx pgx.Tx, orderID int64) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `select exists (select 1 from payments where order_id = $1 and status = 'pending' and receipt_file_id is not null)`,
		orderID).Scan(&ok)
	return ok, err
}

const noReceipt = ` and not exists (select 1 from payments p where p.instance_id = o.instance_id and p.order_id = o.id
	and p.status = 'pending' and p.receipt_file_id is not null)`

// noLivePage keeps an order whose gateway page can still be paid.
const noLivePage = ` and not exists (select 1 from pay_details d where d.instance_id = o.instance_id
	and d.order_ref = o.id::text and d.state = 'open' and d.provider_ref <> '' and d.ask_until > now())`

// dropHeld cancels the user's other unpaid orders that hold the code.
func (s *Store) dropHeld(ctx context.Context, tx pgx.Tx, user int64, code string, except int64) error {
	ids, err := collectIDs(ctx, tx, `select o.id from orders o where o.user_id = $1 and o.status = 'pending' and o.discount_code = $2
		and o.id <> $3`+noReceipt+` order by o.id for update of o`, user, code, except)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.setOrderStatus(ctx, tx, id, []string{OrderPending}, OrderCancelled); err != nil {
			return err
		}
	}
	return nil
}

func collectIDs(ctx context.Context, tx pgx.Tx, q string, args ...any) ([]int64, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return ids, err
}

// ExpireDiscountOrders cancels unpaid orders that have held a code for at
// least minAge (by the database's clock) and have no receipt waiting, which
// gives their uses back. It returns how many it cancelled.
func (s *Store) ExpireDiscountOrders(ctx context.Context, minAge time.Duration) (int, error) {
	n := 0
	err := s.inTx(ctx, "expire held orders", func(tx pgx.Tx) error {
		ids, err := collectIDs(ctx, tx, `select o.id from orders o where o.status = 'pending' and o.discount_code_id is not null
			and o.created_at <= now() - make_interval(secs => $1)`+noReceipt+noLivePage+` order by o.id limit 500 for update of o skip locked`, minAge.Seconds())
		if err != nil {
			return err
		}
		for _, id := range ids {
			if err := s.setOrderStatus(ctx, tx, id, []string{OrderPending}, OrderCancelled); err != nil {
				return err
			}
		}
		n = len(ids)
		return nil
	})
	return n, err
}
