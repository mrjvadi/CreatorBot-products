package payment

import (
	"context"
	"strconv"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/uploader/internal/stars"
)

var _ stars.Sink = (*Service)(nil)

// OnPreCheckout answers Telegram's last check before charging Stars.
func (s *Service) OnPreCheckout(ctx context.Context, q stars.PreCheckout) {
	if s.c.Stars == nil {
		return
	}
	ok := s.eng != nil && s.eng.PreCheckout(ctx, q.FromID, q.Currency, q.TotalAmount, q.Payload)
	msg := ""
	if !ok {
		msg = say("admin.precheckout_dead", nil)
	}
	if err := s.c.Stars.AnswerPreCheckout(ctx, q.ID, ok, msg); err != nil {
		s.c.Log.Warn("answer pre-checkout", "err", err)
	}
}

// OnPaid confirms a Stars payment from Telegram's receipt. A receipt that
// matches no open payment is refunded at once and the admins are told.
func (s *Service) OnPaid(ctx context.Context, e stars.Paid) {
	if s.c.Stars == nil || s.eng == nil {
		return
	}
	p, _, err := s.eng.StarsPaid(ctx, e.FromID, e.Currency, e.TotalAmount, e.Payload, e.ChargeID)
	if err == nil {
		return
	}
	s.c.Log.Warn("confirm stars payment", "payment", p.ID, "err", err)
	if err := s.c.Stars.RefundStarPayment(ctx, e.FromID, e.ChargeID); err != nil {
		s.c.Log.Error("refund of an unmatched stars payment failed", "user", e.FromID, "err", err)
	}
	s.c.Log.Warn("unmatched stars payment refunded", "user", e.FromID)
	text := say("admin.unmatched_stars", kitlang.V{"user": strconv.FormatInt(e.FromID, 10)})
	s.reviewers(ctx, func(chat int64) { s.notify(ctx, chat, text, nil) })
}
