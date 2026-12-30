// Package storetest pays orders the way the bot does, through the payment
// engine and the store's side of it, for tests and the end to end stub.
package storetest

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/trackcode"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Card is the card set up when the store has none yet.
const Card = "6037991234567893"

type orders struct{ st *store.Store }

func (o orders) Payable(ctx context.Context, tx pgx.Tx, ref string, user int64) (payments.Due, error) {
	return o.st.OrderDue(ctx, tx, ref, user)
}

func (o orders) Record(ctx context.Context, tx pgx.Tx, p payments.Payment, was payments.State) (int64, error) {
	return o.st.OrderRecord(ctx, tx, p, was)
}

func (o orders) Settle(ctx context.Context, tx pgx.Tx, p payments.Payment) (bool, error) {
	return o.st.OrderSettle(ctx, tx, p)
}

func (orders) Paid(context.Context, payments.Payment) {}

// WireRefunds makes the store's refunds reach the engine, as the bot does. Call
// it once, before anything runs beside it.
func WireRefunds(st *store.Store) error {
	e, err := engine(st)
	if err != nil {
		return err
	}
	st.OnRefund(e.MarkRefunded)
	return nil
}

func engine(st *store.Store) (*payments.Engine, error) {
	return payments.New(payments.Config{DB: st.Pool(), Instance: st.Instance(), Orders: orders{st}, Box: st.Box(),
		Codes: trackcode.New("vpn:payment:" + st.Instance())})
}

// OpenPayment starts (or returns the open) card payment of an order.
func OpenPayment(ctx context.Context, st *store.Store, order, user int64) (store.Payment, error) {
	e, err := engine(st)
	if err != nil {
		return store.Payment{}, err
	}
	if _, err := e.Method(ctx, payments.KindCard); errors.Is(err, payments.ErrNotFound) {
		if err := e.SetSingleCard(ctx, Card, "Test"); err != nil {
			return store.Payment{}, err
		}
	}
	o, err := e.Open(ctx, store.OrderRef(order), user, payments.KindCard)
	if err != nil {
		return store.Payment{}, store.PayError(err)
	}
	return st.Payment(ctx, o.Payment.ID)
}

// PayWithWallet pays an order from the balance; it also returns what is left.
func PayWithWallet(ctx context.Context, st *store.Store, order, user int64) (store.Payment, int64, error) {
	e, err := engine(st)
	if err != nil {
		return store.Payment{}, 0, err
	}
	if err := e.Adopt(ctx, []payments.Adopted{{Kind: payments.KindWallet, Enabled: true}}); err != nil {
		return store.Payment{}, 0, err
	}
	paid, err := e.PayFromWallet(ctx, store.OrderRef(order), user)
	if err != nil {
		return store.Payment{}, 0, store.PayError(err)
	}
	p, err := st.Payment(ctx, paid.ID)
	if err != nil {
		return p, 0, err
	}
	left, err := st.WalletBalance(ctx, user, p.Currency)
	return p, left, err
}

// SubmitReceipt attaches a receipt to the payer's card payment.
func SubmitReceipt(ctx context.Context, st *store.Store, id, user int64, fileID, uniqueID, kind string) (store.Payment, error) {
	e, err := engine(st)
	if err != nil {
		return store.Payment{}, err
	}
	if _, err := e.SubmitReceipt(ctx, id, user, fileID, uniqueID, kind); err != nil {
		return store.Payment{}, store.PayError(err)
	}
	return st.Payment(ctx, id)
}

// Approve is an admin accepting a payment.
func Approve(ctx context.Context, st *store.Store, id, by int64) (store.Payment, bool, error) {
	return decide(ctx, st, id, func(e *payments.Engine) (payments.Payment, bool, error) { return e.Approve(ctx, id, by) })
}

// Reject is an admin refusing one.
func Reject(ctx context.Context, st *store.Store, id, by int64) (store.Payment, bool, error) {
	return decide(ctx, st, id, func(e *payments.Engine) (payments.Payment, bool, error) { return e.Reject(ctx, id, by) })
}

func decide(ctx context.Context, st *store.Store, id int64, f func(*payments.Engine) (payments.Payment, bool, error)) (store.Payment, bool, error) {
	e, err := engine(st)
	if err != nil {
		return store.Payment{}, false, err
	}
	_, changed, err := f(e)
	if err != nil {
		return store.Payment{}, false, store.PayError(err)
	}
	p, err := st.Payment(ctx, id)
	return p, changed, err
}
