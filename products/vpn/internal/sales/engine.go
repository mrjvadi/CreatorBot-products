package sales

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/gateway/drivers"
	"github.com/mrjvadi/products/kit/trackcode"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const importBatch = 200

// newEngine is the shared payment engine over this bot's store.
func (s *Sales) newEngine(o Options) (*payments.Engine, error) {
	e, err := payments.New(payments.Config{
		DB: s.st.Pool(), Instance: s.st.Instance(), Orders: payOrders{s}, Events: payEvents{s}, Box: s.st.Box(),
		Drivers: drivers.All(), PublicURL: o.PublicURL, Switch: o.Switch, HTTP: o.HTTP, Now: s.now, Log: s.log,
		Codes: trackcode.New("vpn:payment:" + s.st.Instance()),
	})
	if err != nil {
		return nil, err
	}
	s.st.OnRefund(e.MarkRefunded)
	return e, nil
}

// Engine is the shared payment engine.
func (s *Sales) Engine() *payments.Engine { return s.eng }

// TakeOver gives the engine what the bot had before it: the methods of the
// settings and every payment, also those a previous version took after a
// rollback. It runs at every start, before anything is served.
func (s *Sales) TakeOver(ctx context.Context) error {
	if err := s.syncMethods(ctx); err != nil {
		return err
	}
	after, left := int64(0), 0
	for {
		batch, err := s.st.LegacyPayments(ctx, after, importBatch)
		if err != nil || len(batch) == 0 {
			if left > 0 {
				s.log.Warn("earlier payments not taken over", "count", left)
			}
			return err
		}
		skipped, err := s.eng.Import(ctx, batch)
		if err != nil {
			return err
		}
		left += skipped
		after = batch[len(batch)-1].Payment.ID
	}
}

// payOrders is the engine's view of what the bot sells.
type payOrders struct{ s *Sales }

func (o payOrders) Payable(ctx context.Context, tx pgx.Tx, ref string, user int64) (payments.Due, error) {
	return o.s.st.OrderDue(ctx, tx, ref, user)
}

func (o payOrders) Record(ctx context.Context, tx pgx.Tx, p payments.Payment, was payments.State) (int64, error) {
	return o.s.st.OrderRecord(ctx, tx, p, was)
}

func (o payOrders) Settle(ctx context.Context, tx pgx.Tx, p payments.Payment) (bool, error) {
	return o.s.st.OrderSettle(ctx, tx, p)
}

// Paid announces and delivers a paid order, once. A wallet purchase is
// delivered by the caller, which shows the result. A delivery that fails is
// Recover's to finish.
func (o payOrders) Paid(ctx context.Context, p payments.Payment) {
	s := o.s
	if p.Kind == payments.KindWallet {
		return
	}
	first, err := s.st.ClaimPaidNotice(ctx, p.ID)
	if err != nil || !first {
		if err != nil {
			s.log.Warn("claim payment notice", "payment", p.ID, "err", err)
		}
		return
	}
	row, err := s.st.Payment(ctx, p.ID)
	if err != nil {
		s.log.Warn("read paid payment", "payment", p.ID, "err", err)
		return
	}
	s.note.PaymentDecided(ctx, row, true, p.DecidedBy)
	s.afterApproved(ctx, row)
}

// payEvents is what the engine tells people.
type payEvents struct{ s *Sales }

func (e payEvents) row(ctx context.Context, id int64) (store.Payment, bool) {
	p, err := e.s.st.Payment(ctx, id)
	if err != nil {
		e.s.log.Warn("read payment for a notice", "payment", id, "err", err)
	}
	return p, err == nil
}

func (e payEvents) Submitted(ctx context.Context, p payments.Payment) {
	if row, ok := e.row(ctx, p.ID); ok {
		e.s.note.ReceiptSubmitted(ctx, row)
	}
}

func (e payEvents) Decided(ctx context.Context, p payments.Payment, by int64) {
	if p.State != payments.Rejected {
		return // Paid tells a paid one
	}
	if row, ok := e.row(ctx, p.ID); ok {
		e.s.note.PaymentDecided(ctx, row, false, by)
	}
}

func (e payEvents) Held(ctx context.Context, p payments.Payment) {
	e.s.log.Warn("payment held for the owner", slog.Int64("payment", p.ID), slog.String("reason", p.HeldReason))
	row, ok := e.row(ctx, p.ID)
	if !ok {
		return
	}
	e.s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
		return lang.T(ctx, "admin.pay_held", kitlang.V{"payment": row.Code, "reason": payWords(ctx, p.HeldReason)})
	})
}

func (e payEvents) GatewaySetup(ctx context.Context, kind, _ string) {
	e.s.log.Warn("gateway needs setting up", "kind", kind)
	e.s.note.NotifyAdmins(ctx, func(ctx context.Context) string {
		return lang.T(ctx, "admin.gateway_setup", kitlang.V{"method": MethodName(ctx, kind, "")})
	})
}

func (e payEvents) Unmatched(_ context.Context, d payments.Deposit) {
	e.s.log.Warn("bank deposit matched nothing", "deposit", d.ID)
}
