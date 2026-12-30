package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/kit/wallet"
)

// Payment methods and states.
const (
	MethodWallet = "wallet"
	MethodCard   = "card"
	MethodStars  = "stars"

	PayPending  = "pending"
	PayApproved = "approved"
	PayRejected = "rejected"
	PayRefunded = "refunded"
)

// Payment is one attempt to pay for an order.
type Payment struct {
	ID          int64
	Code        string // what people see instead of the row number
	OrderID     int64
	UserID      int64
	OrderKind   string
	Method      string
	Status      string
	Amount      int64
	Currency    string
	Reference   string // 'photo:<unique id>' for a receipt, the charge id for Stars
	Stars       int64
	ReceiptFile string
	ReceiptKind string
	DecidedBy   int64 // 0 = the system
	DecidedAt   time.Time
	CreatedAt   time.Time
	UserName    string
	// Kind is the way of paying: Method, or the provider of a MethodGateway row.
	Kind string
}

const paymentCols = `p.id, p.order_id, o.user_id, o.kind, p.method, p.status, p.amount_minor, p.currency, p.reference,
	coalesce(p.stars, 0), coalesce(p.receipt_file_id, ''), p.receipt_kind, coalesce(p.decided_by, 0), p.decided_at, p.created_at,
	coalesce((select u.tg_username from users u where u.instance_id = o.instance_id and u.telegram_id = o.user_id), ''),
	coalesce(nullif(p.gateway_kind, ''), p.method)`

const paymentFrom = ` from payments p join orders o on o.instance_id = p.instance_id and o.id = p.order_id `

func (s *Store) scanPayment(r pgx.Row) (Payment, error) {
	var p Payment
	var decided *time.Time
	err := r.Scan(&p.ID, &p.OrderID, &p.UserID, &p.OrderKind, &p.Method, &p.Status, &p.Amount, &p.Currency, &p.Reference,
		&p.Stars, &p.ReceiptFile, &p.ReceiptKind, &p.DecidedBy, &decided, &p.CreatedAt, &p.UserName, &p.Kind)
	if decided != nil {
		p.DecidedAt = *decided
	}
	p.Code = s.payCodes.Code(p.ID)
	return p, err
}

// Payment reads one payment or ErrNotFound.
func (s *Store) Payment(ctx context.Context, id int64) (Payment, error) {
	p, err := s.scanPayment(s.pool.QueryRow(ctx, `select `+paymentCols+paymentFrom+`where p.id = $1`, id))
	return p, wrap("payment", err)
}

// PaymentFilter narrows Payments; zero values mean any.
type PaymentFilter struct {
	Status      string
	Method      string
	User        int64
	Code        string // a tracking code; one that is no payment's finds nothing
	OnlyReceipt bool   // card payments that carry a receipt: what an admin decides
	Before      int64
	Limit       int
}

// PaymentCode is the tracking code of a payment known only by its id.
func (s *Store) PaymentCode(id int64) string { return s.payCodes.Code(id) }

// Payments lists newest first.
func (s *Store) Payments(ctx context.Context, f PaymentFilter) ([]Payment, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	var only int64
	if f.Code != "" {
		id, ok := s.payCodes.Row(f.Code)
		if !ok {
			return []Payment{}, nil
		}
		only = id
	}
	rows, err := s.pool.Query(ctx, `select `+paymentCols+paymentFrom+`
		where ($1 = '' or p.status = $1) and ($2 = '' or p.method = $2) and ($3::bigint = 0 or o.user_id = $3)
		  and (not $4 or p.receipt_file_id is not null) and ($5::bigint = 0 or p.id < $5)
		  and ($7::bigint = 0 or p.id = $7)
		order by p.id desc limit $6`, f.Status, f.Method, f.User, f.OnlyReceipt, f.Before, f.Limit, only)
	if err != nil {
		return nil, wrap("payments", err)
	}
	defer rows.Close()
	out := []Payment{}
	for rows.Next() {
		p, err := s.scanPayment(rows)
		if err != nil {
			return nil, wrap("payments", err)
		}
		out = append(out, p)
	}
	return out, wrap("payments", rows.Err())
}

// PendingReceipts counts card payments waiting for an admin.
func (s *Store) PendingReceipts(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `select count(*) from payments where status = 'pending' and receipt_file_id is not null`).Scan(&n)
	return n, wrap("pending receipts", err)
}

// RefundOrder returns a paid order's money to the user's wallet in full (V3):
// the order moves paid → refunded and the credit is tied to the order's
// approved payment, so it can happen once however often it is asked. changed
// is false when it was already refunded.
func (s *Store) RefundOrder(ctx context.Context, orderID int64, reason string) (changed bool, balance int64, err error) {
	err = s.inTx(ctx, "refund order", func(tx pgx.Tx) error {
		o, err := scanOrder(tx.QueryRow(ctx, `select `+orderCols+` from orders o where o.id = $1 for update of o`, orderID))
		if err != nil {
			return err
		}
		switch o.Status {
		case OrderRefunded:
			balance, err = wallet.Balance(ctx, tx, o.UserID, o.Currency)
			return err
		case OrderPaid:
		default:
			return fmt.Errorf("%w: the order is %s, nothing was taken", ErrConflict, o.Status)
		}
		var payID int64
		if err := tx.QueryRow(ctx, `select id from payments where order_id = $1 and status = 'approved' order by id desc limit 1`, orderID).Scan(&payID); err != nil {
			return err
		}
		if o.Amount > 0 {
			_, balance, err = wallet.Apply(ctx, tx, wallet.Move{User: o.UserID, Currency: o.Currency, Delta: o.Amount,
				Reason: wallet.ReasonRefund, PaymentID: payID, Ref: fmt.Sprintf("order:%d", orderID), Note: reason})
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `update payments set status = 'refunded' where id = $1`, payID); err != nil {
			return err
		}
		if s.refunded != nil {
			if err := s.refunded(ctx, tx, payID, 0); err != nil {
				return err
			}
		}
		if err := s.Reverse(ctx, tx, orderID); err != nil {
			return err
		}
		if err := s.setOrderStatus(ctx, tx, orderID, []string{OrderPaid}, OrderRefunded); err != nil {
			return err
		}
		changed = true
		return nil
	})
	return changed, balance, err
}

// RecordPaymentMessage remembers a bot message that shows a payment.
func (s *Store) RecordPaymentMessage(ctx context.Context, paymentID int64, m paymsg.Message) error {
	return paymsg.Record(ctx, s.pool, paymentID, m)
}

// PaymentMessages lists the messages recorded for a payment.
func (s *Store) PaymentMessages(ctx context.Context, paymentID int64) ([]paymsg.Message, error) {
	return paymsg.List(ctx, s.pool, paymentID)
}
