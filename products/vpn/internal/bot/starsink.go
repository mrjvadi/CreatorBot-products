package bot

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/kit/stars"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/sales"
)

// Answerer is the one Stars call the sink makes (kit/stars.API implements it).
type Answerer interface {
	AnswerPreCheckout(ctx context.Context, id string, ok bool, errMsg string) error
}

// StarsSink receives the Stars events the sniffer sees in getUpdates: it
// answers each pre-checkout and records each successful payment. It runs
// inside the poll, before Telegram's offset moves, so a payment is on file
// before it is acknowledged; the work after the money (the account) is
// finished by sales, and by its recovery job when this call is cut short.
type StarsSink struct {
	Sales *sales.Sales
	API   Answerer
	Log   *slog.Logger
	Words *botcopy.Copy
	// Speak is Notifier.Speaking: the payer is answered in their language.
	Speak func(ctx context.Context, user int64) context.Context
}

var _ stars.Sink = StarsSink{}

// OnPreCheckout answers within Telegram's 10 seconds: yes only for the
// payer's own open payment at the amount that was asked.
func (s StarsSink) OnPreCheckout(ctx context.Context, q stars.PreCheckout) {
	ok := s.Sales.PreCheckout(ctx, q.FromID, q.Currency, q.TotalAmount, q.Payload)
	if s.Speak != nil {
		ctx = s.Speak(ctx, q.FromID)
	}
	msg := ""
	if !ok {
		if s.Words != nil {
			msg = s.Words.Words(ctx, "pay.invoice_expired", nil)
		}
	}
	if err := s.API.AnswerPreCheckout(ctx, q.ID, ok, msg); err != nil && s.Log != nil {
		s.Log.Warn("pre-checkout not answered", "err", err)
	}
}

// OnPaid records the payment and does the work, on a context that outlives
// the short one the sniffer gives.
func (s StarsSink) OnPaid(ctx context.Context, p stars.Paid) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	s.Sales.StarsPaid(ctx, p.FromID, p.Currency, p.TotalAmount, p.Payload, p.ChargeID)
}
