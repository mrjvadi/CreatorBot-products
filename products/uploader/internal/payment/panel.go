package payment

import (
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/kit/payments/payhttp"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// PanelChanged records a change made on the payment pages in the bot's audit
// log, and keeps the rows an earlier version reads in step, so rolling the bot
// back never switches on what the owner switched off or shows a card they took
// away.
func (s *Service) PanelChanged(ctx context.Context, actor int64, c payhttp.Change) {
	if s.es == nil {
		return
	}
	target := c.Kind
	if c.ID != 0 {
		target = strings.TrimSpace(target + " " + strconv.FormatInt(c.ID, 10))
	}
	err := s.es.WriteAudit(ctx, store.Audit{Actor: actor, Action: "pay." + c.Action, Target: target,
		Detail: strings.Join(c.Fields, ",")})
	if err != nil {
		s.c.Log.Error("audit a payment setting", "action", c.Action, "err", err)
	}
	if err := s.mirrorChange(ctx, c); err != nil {
		s.c.Log.Error("mirror a payment setting", "action", c.Action, "err", err)
	}
}

// mirrorChange copies a change of an old method into the rows an earlier
// version reads.
func (s *Service) mirrorChange(ctx context.Context, c payhttp.Change) error {
	switch m := pay.Method(c.Kind); {
	case c.Action == payhttp.ChangedCard || c.Action == payhttp.ChangedCardRemoved ||
		c.Action == payhttp.ChangedCardOrder || c.Action == payhttp.ChangedMethod && m == pay.Card:
		return s.mirrorCard(ctx)
	case c.Action == payhttp.ChangedMethod && slices.Contains(pay.Offered, m):
		if err := s.mirrorMethod(ctx, m); err != nil {
			return err
		}
		return s.mirrorSecret(ctx, m, true)
	}
	return nil
}

// DepositsInMenu says whether the panel's menu offers the bank SMS page: SMS
// matching is on, or money one of the messages reported is still nobody's.
func (s *Service) DepositsInMenu(ctx context.Context) bool {
	if s.eng == nil {
		return false
	}
	if s.Switched(ctx, payments.FeatureSMS) {
		return true
	}
	for _, status := range []string{payments.DepositUnmatched, payments.DepositAmbiguous, payments.DepositIgnored} {
		list, err := s.eng.Deposits(ctx, status, 0)
		if err != nil {
			// unknown: show the page rather than hide money
			s.c.Log.Warn("read bank deposits", "err", err)
			return true
		}
		if slices.ContainsFunc(list, unhandled) {
			return true
		}
	}
	return false
}

// unhandled is a deposit somebody still has to look at: unmatched, ambiguous,
// or a sum that arrived too late to be matched.
func unhandled(d payments.Deposit) bool {
	return d.Status != payments.DepositIgnored || d.Note == payments.NoteOld && d.AmountRial > 0
}
