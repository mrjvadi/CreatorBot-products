package payment

import (
	"context"
	"errors"
	"html"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/gateway/drivers"
	"github.com/mrjvadi/products/kit/trackcode"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// engineStore is what carries the engine: the database and the uploader's side
// of its orders.
type engineStore interface {
	Pool() *pgxpool.Pool
	Instance() string
	OrderDue(ctx context.Context, tx pgx.Tx, ref string, user int64) (payments.Due, error)
	OrderRecord(ctx context.Context, tx pgx.Tx, p payments.Payment, was payments.State) (int64, error)
	OrderSettle(ctx context.Context, tx pgx.Tx, p payments.Payment) error
	ClaimNotice(ctx context.Context, id int64) (bool, error)
	OnRefund(f func(ctx context.Context, tx pgx.Tx, id, by int64) error)
	LegacyPayments(ctx context.Context, after int64, limit int) ([]payments.Imported, error)
	SettingsByKeys(ctx context.Context, keys []string) (map[string]string, error)
	AuditDecision(ctx context.Context, by int64, action string, payment int64)
	WriteAudit(ctx context.Context, a store.Audit) error
	GatewayKeys
}

func (s *Service) attach(es engineStore) {
	eng, err := payments.New(payments.Config{
		DB: es.Pool(), Instance: es.Instance(), Orders: orders{s}, Events: events{s}, Box: s.c.Box,
		Drivers: drivers.All(), Switch: s.Switched, HTTP: s.c.HTTP, PublicURL: s.c.PublicURL, BotUser: s.c.BotUser,
		Codes: trackcode.New("uploader:payment:" + es.Instance()), Now: s.c.Now, Log: s.c.Log,
	})
	if err != nil {
		panic(err)
	}
	s.es, s.eng = es, eng
	es.OnRefund(eng.MarkRefunded)
}

// Engine is the shared payment engine; nil when the store cannot carry it.
func (s *Service) Engine() *payments.Engine { return s.eng }

// Code is the tracking code people see for a payment, never its row number.
func (s *Service) Code(id int64) string {
	if s.eng == nil {
		return trackcode.New("uploader:payment:").Code(id)
	}
	return s.eng.Code(id)
}

// orders is the engine's view of what the uploader sells.
type orders struct{ s *Service }

func (o orders) Payable(ctx context.Context, tx pgx.Tx, ref string, user int64) (payments.Due, error) {
	return o.s.es.OrderDue(ctx, tx, ref, user)
}

func (o orders) Record(ctx context.Context, tx pgx.Tx, p payments.Payment, was payments.State) (int64, error) {
	return o.s.es.OrderRecord(ctx, tx, p, was)
}

func (o orders) Settle(ctx context.Context, tx pgx.Tx, p payments.Payment) (bool, error) {
	return false, o.s.es.OrderSettle(ctx, tx, p)
}

// Paid tells the payer and closes the notices, once however often and however
// many at a time it is called: the access itself was granted by Settle.
func (o orders) Paid(ctx context.Context, p payments.Payment) {
	s := o.s
	first, err := s.es.ClaimNotice(ctx, p.ID)
	if err != nil || !first {
		if err != nil {
			s.c.Log.Warn("claim payment notice", "payment", p.ID, "err", err)
		}
		return
	}
	row, err := s.c.Store.Payment(ctx, p.ID)
	if err != nil {
		s.c.Log.Warn("read paid payment", "payment", p.ID, "err", err)
		return
	}
	if p.DecidedBy != 0 {
		s.es.AuditDecision(ctx, p.DecidedBy, "payment.confirm", p.ID)
	}
	s.notifyConfirmed(ctx, row)
	s.finalize(ctx, row, p.DecidedBy)
	if p.Lapsed {
		s.noticeLate(ctx, row)
	}
}

// events is what the engine tells people.
type events struct{ s *Service }

func (e events) row(ctx context.Context, id int64) (store.Payment, bool) {
	p, err := e.s.c.Store.Payment(ctx, id)
	if err != nil {
		e.s.c.Log.Warn("read payment for a notice", "payment", id, "err", err)
	}
	return p, err == nil
}

func (e events) Submitted(ctx context.Context, p payments.Payment) {
	if row, ok := e.row(ctx, p.ID); ok {
		e.s.notifyAdmins(ctx, row)
	}
}

func (e events) Held(ctx context.Context, p payments.Payment) {
	row, ok := e.row(ctx, p.ID)
	if !ok {
		return
	}
	reason := lang.Pay().Printer(kitlang.Default).T(p.HeldReason)
	e.s.tell(ctx, row.TelegramID, "pay.held", e.s.paymentID(row), nil)
	e.s.sendDecision(ctx, row, say("admin.held", kitlang.V{"reason": html.EscapeString(reason)})+"\n\n"+e.s.adminText(row))
}

func (e events) Decided(ctx context.Context, p payments.Payment, by int64) {
	if p.State != payments.Rejected {
		return // Paid tells a paid one; the callers tell the others
	}
	row, ok := e.row(ctx, p.ID)
	if !ok {
		return
	}
	if by != 0 {
		e.s.es.AuditDecision(ctx, by, "payment.reject", p.ID)
	}
	e.s.tell(ctx, row.TelegramID, "pay.unconfirmed", e.s.paymentID(row), nil)
	e.s.finalize(ctx, row, by)
}

func (e events) GatewaySetup(ctx context.Context, kind, message string) {
	text := say("admin.gateway_setup", kitlang.V{"method": html.EscapeString(e.s.MethodName(pay.Method(kind))),
		"message": html.EscapeString(message)})
	e.s.reviewers(ctx, func(chat int64) { e.s.notify(ctx, chat, text, nil) })
}

func (e events) Unmatched(ctx context.Context, d payments.Deposit) {
	amount := say("admin.unknown_amount", nil)
	if d.AmountRial > 0 {
		amount = Money(d.AmountRial/10, pay.IRT)
	}
	text := say("admin.unmatched", kitlang.V{"amount": html.EscapeString(amount), "id": strconv.FormatInt(d.ID, 10)})
	e.s.reviewers(ctx, func(chat int64) { e.s.notify(ctx, chat, text, nil) })
}

// Run expires held attempts every interval and does the engine's due work (ask
// the gateways, redeliver) every few seconds, until ctx ends.
func (s *Service) Run(ctx context.Context, interval time.Duration) {
	expire := time.NewTicker(interval)
	defer expire.Stop()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-expire.C:
			s.ExpireHeld(ctx)
		case <-tick.C:
			if s.eng != nil {
				s.eng.Tick(ctx)
			}
		}
	}
}

// errOf turns the engine's refusals into what callers branch on.
func errOf(err error) error {
	switch {
	case errors.Is(err, payments.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, payments.ErrDuplicate):
		return ErrDuplicateRef
	case errors.Is(err, payments.ErrState), errors.Is(err, payments.ErrDecided):
		return store.ErrNotPending
	case errors.Is(err, payments.ErrInvalid):
		return invalid("%s", err.Error())
	}
	return err
}
