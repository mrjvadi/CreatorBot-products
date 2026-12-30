package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Order kinds.
const (
	KindBuy         = "buy"
	KindRenew       = "renew"
	KindExtraVolume = "extra_volume"
	KindExtraDays   = "extra_days"
	KindMove        = "move"
	KindTopup       = "topup"
)

// Order states. paid = the money is taken and the work is not done yet;
// fulfilled = done; refunded = the money went back to the wallet.
const (
	OrderPending   = "pending"
	OrderPaid      = "paid"
	OrderFulfilled = "fulfilled"
	OrderFailed    = "failed"
	OrderRefunded  = "refunded"
	OrderCancelled = "cancelled"
)

// OrderDetail is what an order needs beyond its columns. The username and the
// panel are chosen once and kept here, so a retry of the same order adopts the
// account it already made instead of making another (V2).
type OrderDetail struct {
	LocationID   int    `json:"location_id,omitempty"`
	PanelID      int    `json:"panel_id,omitempty"`
	Username     string `json:"username,omitempty"`
	ExtraGB      int    `json:"extra_gb,omitempty"`
	ExtraDays    int    `json:"extra_days,omitempty"`
	ToLocationID int    `json:"to_location_id,omitempty"`
	ToPanelID    int    `json:"to_panel_id,omitempty"`
	ToUsername   string `json:"to_username,omitempty"`
	FailReason   string `json:"fail_reason,omitempty"` // a class, never a panel message
	// CustomGB and CustomDays are the plan a customer composed; 0 for a product.
	CustomGB   int `json:"custom_gb,omitempty"`
	CustomDays int `json:"custom_days,omitempty"`
}

// Order is one request to buy something.
type Order struct {
	ID         int64
	UserID     int64
	Kind       string
	Key        string
	Status     string
	Amount     int64
	Currency   string
	ProductID  int
	ServiceID  int64
	Detail     OrderDetail
	CreatedAt  time.Time
	UpdatedAt  time.Time
	UserName   string // @username of the buyer, for lists
	ProductTxt string // the product's current title, for lists
	// What the order was sold for: the price before the code (Amount when
	// there is none), what the code gave, and the code.
	BaseAmount   int64
	Discount     int64
	DiscountCode string
}

// NewOrder opens an order.
type NewOrder struct {
	User      int64
	Kind      string
	Key       string // one request, at most one order, whatever is retried
	Amount    int64
	Currency  string
	ProductID int
	ServiceID int64
	Detail    OrderDetail
}

const orderCols = `o.id, o.user_id, o.kind, o.idempotency_key, o.status, o.amount_minor, o.currency,
	coalesce(o.product_id, 0), coalesce(o.service_id, 0), o.detail, o.created_at, o.updated_at,
	coalesce((select u.tg_username from users u where u.instance_id = o.instance_id and u.telegram_id = o.user_id), ''),
	coalesce((select p.title from products p where p.instance_id = o.instance_id and p.id = o.product_id), ''),
	coalesce(o.base_minor, o.amount_minor), o.discount_minor, o.discount_code`

func scanOrder(r pgx.Row) (Order, error) {
	var o Order
	var raw []byte
	err := r.Scan(&o.ID, &o.UserID, &o.Kind, &o.Key, &o.Status, &o.Amount, &o.Currency, &o.ProductID, &o.ServiceID,
		&raw, &o.CreatedAt, &o.UpdatedAt, &o.UserName, &o.ProductTxt, &o.BaseAmount, &o.Discount, &o.DiscountCode)
	if err == nil && len(raw) > 0 {
		err = json.Unmarshal(raw, &o.Detail)
	}
	return o, err
}

// CreateOrder opens an order, or returns the one the same key opened before
// (created is false). A key reused for another user or kind is ErrConflict.
func (s *Store) CreateOrder(ctx context.Context, in NewOrder) (o Order, created bool, err error) {
	raw, err := json.Marshal(in.Detail)
	if err != nil {
		return Order{}, false, wrap("create order", err)
	}
	row := s.pool.QueryRow(ctx, `
		with ins as (
			insert into orders (user_id, kind, idempotency_key, amount_minor, currency, product_id, service_id, detail)
			values ($1, $2, $3, $4, $5, nullif($6, 0), nullif($7, 0::bigint), $8)
			on conflict (instance_id, idempotency_key) do nothing returning id)
		select id from ins`, in.User, in.Kind, in.Key, in.Amount, in.Currency, in.ProductID, in.ServiceID, raw)
	var id int64
	switch err := row.Scan(&id); {
	case err == nil:
		o, err = s.Order(ctx, id)
		return o, true, err
	case errors.Is(err, pgx.ErrNoRows):
		o, err = scanOrder(s.pool.QueryRow(ctx, `select `+orderCols+` from orders o where o.idempotency_key = $1`, in.Key))
		if err != nil {
			return Order{}, false, wrap("create order", err)
		}
		if o.UserID != in.User || o.Kind != in.Kind {
			return Order{}, false, fmt.Errorf("%w: the key belongs to another request", ErrConflict)
		}
		return o, false, nil
	default:
		return Order{}, false, wrap("create order", err)
	}
}

// Order reads one order or ErrNotFound.
func (s *Store) Order(ctx context.Context, id int64) (Order, error) {
	o, err := scanOrder(s.pool.QueryRow(ctx, `select `+orderCols+` from orders o where o.id = $1`, id))
	return o, wrap("order", err)
}

// OrderFilter narrows Orders; zero values mean any.
type OrderFilter struct {
	Status string
	User   int64
	Kind   string
	Before int64 // keyset: ids below
	Limit  int
	// Waiting keeps only what is not finished and needs somebody: a receipt to
	// decide or a paid order not made yet. Oldest first.
	Waiting bool
}

// Orders lists newest first.
func (s *Store) Orders(ctx context.Context, f OrderFilter) ([]Order, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	rows, err := s.pool.Query(ctx, `select `+orderCols+` from orders o
		where ($1 = '' or o.status = $1) and ($2::bigint = 0 or o.user_id = $2) and ($3 = '' or o.kind = $3) and ($4::bigint = 0 or o.id < $4)
			and (not $6::boolean or o.status = 'paid' or (o.status = 'pending' and exists (select 1 from payments p
				where p.instance_id = o.instance_id and p.order_id = o.id and p.status = 'pending' and p.receipt_file_id is not null)))
		order by case when $6 then o.id end, o.id desc limit $5`, f.Status, f.User, f.Kind, f.Before, f.Limit, f.Waiting)
	if err != nil {
		return nil, wrap("orders", err)
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, wrap("orders", err)
		}
		out = append(out, o)
	}
	return out, wrap("orders", rows.Err())
}

// PaidOrders lists the orders that have been paid but not done, and not tried
// for at least minAge (by the database's clock), the longest untried first:
// what the recovery job finishes after a crash.
func (s *Store) PaidOrders(ctx context.Context, minAge time.Duration, limit int) ([]Order, error) {
	rows, err := s.pool.Query(ctx, `select `+orderCols+` from orders o
		where o.status = 'paid' and o.updated_at <= now() - make_interval(secs => $1) order by o.updated_at, o.id limit $2`, minAge.Seconds(), limit)
	if err != nil {
		return nil, wrap("paid orders", err)
	}
	defer rows.Close()
	out := []Order{}
	for rows.Next() {
		o, err := scanOrder(rows)
		if err != nil {
			return nil, wrap("paid orders", err)
		}
		out = append(out, o)
	}
	return out, wrap("paid orders", rows.Err())
}

// TouchPaidOrder marks a paid order as being tried now, so that orders which
// keep waiting do not hold back the others.
func (s *Store) TouchPaidOrder(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update orders set updated_at = now() where id = $1 and status = 'paid'`, id)
	return wrap("touch paid order", err)
}

// UpdateOrderDetail changes the detail of an order that is not finished yet.
// f runs on the stored value under a row lock.
func (s *Store) UpdateOrderDetail(ctx context.Context, id int64, f func(*OrderDetail)) (Order, error) {
	var out Order
	err := s.inTx(ctx, "order detail", func(tx pgx.Tx) error {
		o, err := scanOrder(tx.QueryRow(ctx, `select `+orderCols+` from orders o where o.id = $1 for update of o`, id))
		if err != nil {
			return err
		}
		if o.Status != OrderPending && o.Status != OrderPaid {
			return fmt.Errorf("%w: the order is %s", ErrConflict, o.Status)
		}
		f(&o.Detail)
		raw, err := json.Marshal(o.Detail)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `update orders set detail = $2, updated_at = now() where id = $1`, id, raw); err != nil {
			return err
		}
		out = o
		return nil
	})
	return out, err
}

// ClearFailReason removes the reason an order waited, once it is delivered
// (UpdateOrderDetail leaves finished orders alone).
func (s *Store) ClearFailReason(ctx context.Context, id int64) error {
	_, err := s.pool.Exec(ctx, `update orders set detail = detail - 'fail_reason' where id = $1`, id)
	return wrap("clear fail reason", err)
}

// setOrderStatus moves an order between states inside tx. An order that is
// not in one of the from states is left alone (the caller's own checks have
// decided what that means). An order that ends without being done gives its
// discount code's use back.
func (s *Store) setOrderStatus(ctx context.Context, tx pgx.Tx, id int64, from []string, to string) error {
	tag, err := tx.Exec(ctx, `update orders set status = $3, updated_at = now() where id = $1 and status = any($2)`, id, from, to)
	if err != nil || tag.RowsAffected() == 0 {
		return err
	}
	switch to {
	case OrderCancelled, OrderRefunded, OrderFailed:
		return s.releaseDiscount(ctx, tx, id)
	}
	return nil
}

// CancelOrder drops an order nobody paid.
func (s *Store) CancelOrder(ctx context.Context, id, user int64) error {
	return s.inTx(ctx, "cancel order", func(tx pgx.Tx) error {
		var found int64
		err := tx.QueryRow(ctx, `select id from orders where id = $1 and user_id = $2 and status = 'pending' for update`, id, user).Scan(&found)
		if err != nil {
			return err
		}
		return s.setOrderStatus(ctx, tx, id, []string{OrderPending}, OrderCancelled)
	})
}
