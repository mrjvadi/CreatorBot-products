package payment

import (
	"context"
	"html"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

const (
	roleUser  = "user"
	roleAdmin = "admin"
)

// TrackUserMessage remembers the payer's "waiting for approval" message so the
// decision can edit it. Best effort: a failure is logged and nothing else.
func (s *Service) TrackUserMessage(ctx context.Context, paymentID, chat, message int64) {
	if message == 0 {
		return
	}
	s.track(ctx, paymentID, store.PaymentMessage{ChatID: chat, MessageID: message, Role: roleUser})
}

// Tracks reports whether the message is one the service will edit on a decision.
func (s *Service) Tracks(ctx context.Context, paymentID, chat, message int64) bool {
	ms, err := s.c.Store.PaymentMessages(ctx, paymentID)
	if err != nil {
		return false
	}
	for _, m := range ms {
		if m.ChatID == chat && m.MessageID == message {
			return true
		}
	}
	return false
}

func (s *Service) track(ctx context.Context, paymentID int64, m store.PaymentMessage) {
	if err := s.c.Store.RecordPaymentMessage(ctx, paymentID, m); err != nil {
		s.c.Log.Warn("record payment message", "payment", paymentID, "err", err)
	}
}

// say is one of the uploader's admin texts, in its language.
func say(key string, v kitlang.V) string { return lang.Own.Bundle().Printer(kitlang.Default).T(key, v) }

// adminText is the notice an admin gets for a payment, without any decision.
func (s *Service) adminText(p store.Payment) string {
	ref := say("admin.payment.ref", kitlang.V{"ref": html.EscapeString(p.ExternalRef)})
	if p.ReceiptFileID != "" {
		ref = say("admin.payment.photo", nil)
	}
	if p.CodeLapsed {
		ref += "\n" + say("admin.payment.late_code", kitlang.V{"code": html.EscapeString(p.DiscountCode)})
	}
	return say("admin.payment", kitlang.V{"id": s.Code(p.ID), "user": strconv.FormatInt(p.TelegramID, 10),
		"subject": html.EscapeString(subjectOf(p)), "method": html.EscapeString(s.MethodName(p.Method)),
		"amount": html.EscapeString(Money(p.AmountMinor, p.Currency)), "ref": ref})
}

// reviewers calls f for every admin who decides payments.
func (s *Service) reviewers(ctx context.Context, f func(chat int64)) {
	admins, err := s.c.Store.Admins(ctx)
	if err != nil {
		s.c.Log.Warn("list admins for payment", "err", err)
		return
	}
	for _, a := range admins {
		if a.Can(admin.ManageUsers) {
			f(a.TelegramID)
		}
	}
}

// decisionKeyboard is the two buttons under a payment waiting for an admin.
func decisionKeyboard(id int64) *tg.InlineKeyboardMarkup {
	n := strconv.FormatInt(id, 10)
	return &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{
		{Text: say("button.admin.approve", nil), CallbackData: "pa:c:" + n, Style: "success"},
		{Text: say("button.admin.reject", nil), CallbackData: "pa:r:" + n},
	}}}
}

func (s *Service) notifyAdmins(ctx context.Context, p store.Payment) {
	s.sendDecision(ctx, p, s.adminText(p))
}

// sendDecision sends every reviewer the text with the decision buttons (and
// the receipt picture), and remembers the message.
func (s *Service) sendDecision(ctx context.Context, p store.Payment, text string) {
	kb := decisionKeyboard(p.ID)
	m, tracked := s.c.Notifier.(Messenger)
	s.reviewers(ctx, func(chat int64) {
		if !tracked {
			s.notify(ctx, chat, text, kb)
			return
		}
		var id int64
		var err error
		media := p.ReceiptFileID != ""
		if media {
			id, err = m.SendMedia(ctx, chat, p.ReceiptKind, p.ReceiptFileID, text, kb)
			if err != nil {
				// A file_id the admin's client cannot show: fall back to text so
				// the decision buttons still arrive.
				s.c.Log.Info("receipt not delivered as media", "chat", chat, "err", err)
				media = false
			}
		}
		if !media {
			id, err = m.SendText(ctx, chat, text, kb)
		}
		if err != nil {
			s.c.Log.Info("payment notice not delivered", "chat", chat, "err", err)
			return
		}
		s.track(ctx, p.ID, store.PaymentMessage{ChatID: chat, MessageID: id, Role: roleAdmin, Media: media})
	})
}

// noButtons removes an inline keyboard when passed to an edit.
var noButtons = &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{}}

// finalize edits every tracked message of a payment to show the decision: the
// payer's message says confirmed / rejected, each admin notice says who decided
// and loses its buttons. A message that cannot be edited (too old, deleted) is
// logged and skipped: the decision itself is already made.
func (s *Service) finalize(ctx context.Context, p store.Payment, by int64) {
	m, ok := s.c.Notifier.(Messenger)
	if !ok {
		return
	}
	msgs, err := s.c.Store.PaymentMessages(ctx, p.ID)
	if err != nil {
		s.c.Log.Warn("list payment messages", "payment", p.ID, "err", err)
		return
	}
	approved := p.Status == pay.Confirmed
	for _, x := range msgs {
		edit := func(text string) error {
			if x.Media {
				return m.EditCaption(ctx, x.ChatID, x.MessageID, text, noButtons)
			}
			return m.EditText(ctx, x.ChatID, x.MessageID, text, noButtons)
		}
		var err error
		if x.Role == roleUser {
			err = s.c.Texts.Say(ctx, x.ChatID, decisionKey(p, approved), bottext.Values{"subject": subjectOf(p)}, edit)
		} else {
			err = edit(s.adminVerdict(p, by, approved))
		}
		if err != nil {
			s.c.Log.Info("payment message not edited", "payment", p.ID, "chat", x.ChatID, "message", x.MessageID, "err", err)
		}
	}
}

// decisionKey is the text the payer's "waiting" message turns into.
func decisionKey(p store.Payment, approved bool) string {
	switch {
	case !approved:
		return "pay.rejected"
	case p.Kind == pay.KindTopup:
		return "pay.approved_topup"
	}
	return "pay.approved"
}

// adminVerdict is an admin's notice once the payment is decided.
func (s *Service) adminVerdict(p store.Payment, by int64, approved bool) string {
	who := say("admin.system", nil)
	if by != 0 {
		who = `<a href="tg://user?id=` + strconv.FormatInt(by, 10) + `">` + strconv.FormatInt(by, 10) + `</a>`
	}
	key := "admin.rejected"
	if approved {
		key = "admin.approved"
	}
	return s.adminText(p) + "\n\n" + say(key, kitlang.V{"who": who})
}

// tell sends a payer the owner's words for key, with kb under them.
func (s *Service) tell(ctx context.Context, chat int64, key string, vals bottext.Values, kb *tg.InlineKeyboardMarkup) {
	if s.c.Notifier == nil {
		return
	}
	kb = botcopy.Arranged(ctx, s.c.Texts, key, kb)
	err := s.c.Texts.Say(ctx, chat, key, vals, func(html string) error {
		return s.c.Notifier.Notify(ctx, chat, html, kb)
	})
	if err != nil {
		s.c.Log.Info("payment notice not delivered", "chat", chat, "err", err)
	}
}

// userButton is a declared button with its fixed callback data.
func (s *Service) userButton(ctx context.Context, key, data, style string) []tg.InlineKeyboardButton {
	return []tg.InlineKeyboardButton{{Text: s.c.Texts.Button(ctx, key), CallbackData: data, Style: style}}
}

func (s *Service) notify(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) {
	if s.c.Notifier == nil {
		return
	}
	if err := s.c.Notifier.Notify(ctx, chat, text, kb); err != nil {
		s.c.Log.Info("payment notice not delivered", "chat", chat, "err", err)
	}
}
