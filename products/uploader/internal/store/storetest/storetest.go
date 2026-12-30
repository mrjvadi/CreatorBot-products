// Package storetest writes payments the way the payment engine does, through
// the store's own order methods. It is for tests and the panel's demo data:
// the bot itself writes payments only through the engine.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// receiptRefPrefix starts the reference of a payment proved by a receipt
// photo, so the same picture cannot prove two payments.
const receiptRefPrefix = "photo:"

// CreatePayment opens a pending payment for a plan at the plan's price.
func CreatePayment(ctx context.Context, s *store.Store, user, planID int64, m pay.Method, forCode string) (store.Payment, error) {
	plan, err := s.Plan(ctx, planID)
	if err != nil {
		return store.Payment{}, err
	}
	subj := pay.Subject{Kind: pay.KindPlan, PlanID: planID, Currency: plan.Currency, Amount: plan.PriceMinor}
	return open(ctx, s, user, subj, m, forCode)
}

// CreateSubjectPayment opens a pending payment for a top-up, a series or an
// episode at the amount the subject carries.
func CreateSubjectPayment(ctx context.Context, s *store.Store, user int64, subj pay.Subject, m pay.Method, forCode string) (store.Payment, error) {
	return open(ctx, s, user, subj, m, forCode)
}

// CreateDiscountedPayment opens a pending payment holding one use of the
// subject's code, at what the code leaves to pay.
func CreateDiscountedPayment(ctx context.Context, s *store.Store, user int64, subj pay.Subject, m pay.Method, forCode string, now time.Time) (store.Payment, error) {
	base, cur, err := s.ItemPrice(ctx, subj.Kind, subj.PlanID, subj.SeriesID, subj.CodeID)
	if err != nil {
		return store.Payment{}, err
	}
	q, err := s.Quote(ctx, discount.Ref{ID: subj.DiscountID}, discount.Order{User: user, Base: base, Currency: string(cur)}, now)
	if err != nil {
		return store.Payment{}, err
	}
	subj.Amount, subj.Currency = q.Pay, cur
	return open(ctx, s, user, subj, m, forCode)
}

func open(ctx context.Context, s *store.Store, user int64, subj pay.Subject, m pay.Method, forCode string) (store.Payment, error) {
	p := payments.Payment{Order: pay.Order{Subject: subj, ForCode: forCode}.Ref(), User: user, Kind: string(m),
		State: payments.Open, Price: subj.Amount, Currency: string(subj.Currency)}
	var id int64
	err := inTx(ctx, s, func(tx pgx.Tx) (err error) {
		id, err = s.OrderRecord(ctx, tx, p, "")
		return err
	})
	if err != nil {
		return store.Payment{}, err
	}
	return s.Payment(ctx, id)
}

// SubmitReference attaches what the payer typed to their pending payment.
func SubmitReference(ctx context.Context, s *store.Store, id, user int64, ref string) (store.Payment, error) {
	return prove(ctx, s, id, user, payments.Payment{Reference: ref}, pay.Card, pay.TONWal, pay.TRONWal)
}

// SubmitReceipt attaches a receipt photo to the payer's pending card payment.
func SubmitReceipt(ctx context.Context, s *store.Store, id, user int64, fileID, uniqueID, kind string) (store.Payment, error) {
	proof := payments.Payment{Reference: receiptRefPrefix + uniqueID, ReceiptFile: fileID, ReceiptKind: kind}
	return prove(ctx, s, id, user, proof, pay.Card)
}

func prove(ctx context.Context, s *store.Store, id, user int64, proof payments.Payment, allowed ...pay.Method) (store.Payment, error) {
	was, err := s.Payment(ctx, id)
	if err != nil {
		return store.Payment{}, err
	}
	ok := false
	for _, m := range allowed {
		ok = ok || was.Method == m
	}
	if !ok || was.TelegramID != user || was.Status != pay.Pending {
		return store.Payment{}, store.ErrNotFound
	}
	proof.ID, proof.State = id, payments.Open
	if err := inTx(ctx, s, func(tx pgx.Tx) error {
		_, err := s.OrderRecord(ctx, tx, proof, payments.Open)
		return err
	}); err != nil {
		return store.Payment{}, err
	}
	return s.Payment(ctx, id)
}

// ConfirmPayment pays a payment and grants what it bought; changed is false
// when it was paid already. by 0 is the system; ref, when not empty, becomes
// the payment's reference.
func ConfirmPayment(ctx context.Context, s *store.Store, id, by int64, ref string, now time.Time) (store.Payment, bool, error) {
	p, changed, err := decide(ctx, s, id, payments.Payment{State: payments.Paid, DecidedBy: by, DecidedAt: now, Reference: ref})
	if changed {
		s.AuditDecision(ctx, 0, "payment.confirm", id)
	}
	return p, changed, err
}

// RejectPayment is an admin saying no.
func RejectPayment(ctx context.Context, s *store.Store, id, by int64, now time.Time) (store.Payment, bool, error) {
	p, changed, err := decide(ctx, s, id, payments.Payment{State: payments.Rejected, DecidedBy: by, DecidedAt: now})
	if changed {
		s.AuditDecision(ctx, 0, "payment.reject", id)
	}
	return p, changed, err
}

// FailPayment records that the gateway refused for good.
func FailPayment(ctx context.Context, s *store.Store, id int64, now time.Time) (store.Payment, bool, error) {
	return decide(ctx, s, id, payments.Payment{State: payments.Failed, DecidedAt: now})
}

var states = map[pay.Status]payments.State{ //nolint:gochecknoglobals // a fixed table
	pay.Pending: payments.Open, pay.Confirmed: payments.Paid, pay.Failed: payments.Failed,
	pay.Rejected: payments.Rejected, pay.Refunded: payments.Refunded,
}

var statuses = map[payments.State]pay.Status{ //nolint:gochecknoglobals // a fixed table
	payments.Paid: pay.Confirmed, payments.Failed: pay.Failed, payments.Rejected: pay.Rejected,
}

func decide(ctx context.Context, s *store.Store, id int64, to payments.Payment) (store.Payment, bool, error) {
	was, err := s.Payment(ctx, id)
	if err != nil {
		return store.Payment{}, false, err
	}
	switch want := statuses[to.State]; {
	case was.Status == want:
		return was, false, nil
	case !pay.CanMove(was.Status, want):
		return was, false, store.ErrNotPending
	}
	to.ID = id
	err = inTx(ctx, s, func(tx pgx.Tx) error {
		if _, err := s.OrderRecord(ctx, tx, to, states[was.Status]); err != nil {
			return err
		}
		if to.State != payments.Paid {
			return nil
		}
		return s.OrderSettle(ctx, tx, to)
	})
	if errors.Is(err, payments.ErrDecided) {
		// somebody else was quicker: the same answer, or none
		return decide(ctx, s, id, to)
	}
	if err != nil {
		return store.Payment{}, false, err
	}
	out, err := s.Payment(ctx, id)
	return out, true, err
}

// inTx runs f in a transaction; a unique violation is store.ErrConflict.
func inTx(ctx context.Context, s *store.Store, f func(tx pgx.Tx) error) error {
	err := pgx.BeginFunc(ctx, s.Pool(), f)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return fmt.Errorf("storetest: %w", store.ErrConflict)
	}
	return err
}
