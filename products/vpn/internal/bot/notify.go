package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// Notifier is how sales and the jobs reach people through the bot. sales needs
// it before the bot exists (the bot needs sales), so it is made first and
// bound once the bot is built; until then it says nothing.
type Notifier struct{ b *Bot }

// NewNotifier makes a notifier that is not bound to a bot yet.
func NewNotifier() *Notifier { return &Notifier{} }

// Bind makes the notifier speak through b. Call it before the bot runs.
func (n *Notifier) Bind(b *Bot) { n.b = b }

var _ sales.Notifier = (*Notifier)(nil)

// Speaking is ctx in the language of user.
func (n *Notifier) Speaking(ctx context.Context, user int64) context.Context {
	if n.b == nil {
		return ctx
	}
	return n.b.speaking(ctx, user)
}

// Tell sends one customer a message; a blocked bot is not an error worth more
// than a log line.
func (n *Notifier) Tell(ctx context.Context, user int64, note botcopy.Note) {
	if n.b == nil {
		return
	}
	ctx = n.b.about(ctx, user)
	var kb *bottext.Keyboard
	if note.Renew != 0 {
		kb = kbOf("reminder", n.b.btn(ctx, "svc.renew", fmt.Sprintf("m:r:%d", note.Renew)))
	}
	if _, err := n.b.post(ctx, user, 0, kb, "\n", part{key: note.Key, v: note.Values}); err != nil {
		n.b.log.Info("customer not notified", "user", user, "err", err)
	}
}

// Notify sends words an admin typed, already escaped.
func (n *Notifier) Notify(ctx context.Context, user int64, text string) {
	if n.b == nil {
		return
	}
	if _, err := n.b.tg.SendMessage(ctx, user, text, nil); err != nil {
		n.b.log.Info("customer not notified", "user", user, "err", err)
	}
}

// moneyAdmins are the admins who may handle payments.
func (b *Bot) moneyAdmins(ctx context.Context) []admin.Admin {
	all, err := b.st.Admins(ctx)
	if err != nil {
		b.log.Warn("admins unreadable", "err", err)
		return nil
	}
	out := all[:0:0]
	for _, a := range all {
		if admin.MayWrite(a, admin.Payments) {
			out = append(out, a)
		}
	}
	return out
}

// ShareAlert tells the admins who manage users that one service is used from
// many addresses. It offers nothing that switches it off by itself.
func (n *Notifier) ShareAlert(ctx context.Context, v store.Service, addresses, limit int) {
	if n.b == nil {
		return
	}
	all, err := n.b.st.Admins(ctx)
	if err != nil {
		n.b.log.Warn("admins unreadable", "err", err)
		return
	}
	for _, a := range all {
		if !a.Can(admin.Users) {
			continue
		}
		actx := n.b.speaking(ctx, a.TelegramID)
		p := lang.Printer(actx)
		text := p.T("admin.share_alert", kitlang.V{"account": texts.Esc(v.Username), "user": strconv.FormatInt(v.UserID, 10),
			"n": p.Int(int64(addresses)), "limit": p.Int(int64(limit))})
		if _, err := n.b.tg.SendMessage(ctx, a.TelegramID, text, nil); err != nil {
			n.b.log.Info("admin not notified", "admin", a.TelegramID, "err", err)
		}
	}
}

// NotifyAdmins tells every admin who handles money.
func (n *Notifier) NotifyAdmins(ctx context.Context, say func(context.Context) string) {
	if n.b == nil {
		return
	}
	for _, a := range n.b.moneyAdmins(ctx) {
		if _, err := n.b.tg.SendMessage(ctx, a.TelegramID, say(n.b.speaking(ctx, a.TelegramID)), nil); err != nil {
			n.b.log.Info("admin not notified", "admin", a.TelegramID, "err", err)
		}
	}
}

// orderWhat is what an admin reads a payment or an order was for.
func orderWhat(ctx context.Context, kind string) string {
	switch kind {
	case store.KindBuy, store.KindRenew, store.KindExtraVolume, store.KindExtraDays, store.KindMove, store.KindTopup:
		return lang.T(ctx, "admin.what."+kind)
	}
	return kind
}

// adminText is the notice an admin gets for a payment, without any decision.
func adminText(ctx context.Context, p store.Payment) string {
	who := fmt.Sprintf("<code>%d</code>", p.UserID)
	if p.UserName != "" {
		who += " @" + texts.Esc(p.UserName)
	}
	v := kitlang.V{"payment": p.Code, "who": who, "what": orderWhat(ctx, p.OrderKind),
		"amount": texts.Money(ctx, p.Amount, p.Currency)}
	if p.ReceiptFile == "" && p.Method == store.MethodGateway {
		v["method"], v["hash"] = sales.MethodName(ctx, p.Kind, ""), texts.Esc(p.Reference)
		return lang.T(ctx, "admin.hash", v)
	}
	return lang.T(ctx, "admin.receipt", v)
}

// ReceiptSubmitted shows the receipt to every admin who handles money, with
// the two decision buttons; each message is remembered so the decision edits it.
func (n *Notifier) ReceiptSubmitted(ctx context.Context, p store.Payment) {
	if n.b == nil {
		return
	}
	for _, a := range n.b.moneyAdmins(ctx) {
		actx := n.b.speaking(ctx, a.TelegramID)
		kb := botkit.NewKb().Row(botkit.BtnSuccess(lang.T(actx, "button.admin.approve"), fmt.Sprintf("pa:a:%d", p.ID)),
			botkit.BtnDanger(lang.T(actx, "button.admin.reject"), fmt.Sprintf("pa:r:%d", p.ID)))
		m, media, err := n.b.sendProof(ctx, a.TelegramID, adminText(actx, p), p, kb.Markup())
		if err != nil {
			continue
		}
		if err := n.b.st.RecordPaymentMessage(ctx, p.ID, paymsg.Message{ChatID: a.TelegramID, MessageID: m.MessageID, Role: paymsg.RoleAdmin, Media: media}); err != nil {
			n.b.log.Warn("payment message not recorded", "payment", p.ID, "err", err)
		}
	}
}

// sendProof sends an admin the notice of a payment to decide, with its receipt
// picture when it has one; media says the notice is that picture's caption.
func (b *Bot) sendProof(ctx context.Context, admin int64, text string, p store.Payment, kb *tg.InlineKeyboardMarkup) (tg.Message, bool, error) {
	if p.ReceiptFile != "" {
		m, err := b.tg.SendFileOpts(ctx, admin, p.ReceiptKind, p.ReceiptFile, text, tg.SendOpts{ParseMode: "HTML", ReplyMarkup: kb})
		if err == nil {
			return m, true, nil
		}
		// a file the admin's client cannot show: text, so the buttons still arrive
		b.log.Info("receipt not delivered as media", "admin", admin, "err", err)
	}
	m, err := b.tg.SendMessage(ctx, admin, text, kb)
	return m, false, err
}

// PaymentDecided edits the payer's message and every admin's notice to show
// the decision; the admin notices lose their buttons.
func (n *Notifier) PaymentDecided(ctx context.Context, p store.Payment, approved bool, by int64) {
	if n.b == nil {
		return
	}
	msgs, err := n.b.st.PaymentMessages(ctx, p.ID)
	if err != nil {
		n.b.log.Warn("payment messages unreadable", "payment", p.ID, "err", err)
		return
	}
	var admins []paymsg.Message
	told := false
	for _, m := range msgs {
		if m.Role == paymsg.RoleUser {
			n.b.decidedForPayer(ctx, m, p, approved)
			told = true
			continue
		}
		admins = append(admins, m)
	}
	// a provider's payment has no «receipt received» message to edit
	if !told && p.Method == store.MethodGateway {
		key := "pay.refused"
		if approved {
			key = "pay.confirmed"
		}
		n.Tell(n.b.about(ctx, p.UserID), p.UserID, botcopy.Note{Key: key, Values: bottext.Values{"payment": p.Code}})
	}
	paymsg.EditAll(ctx, n.b.tg, admins, func(m paymsg.Message) string {
		actx := n.b.speaking(ctx, m.ChatID)
		who := lang.T(actx, "admin.system")
		if by != 0 {
			who = fmt.Sprintf(`<a href="tg://user?id=%d">%d</a>`, by, by)
		}
		verdict := "admin.rejected"
		if approved {
			verdict = "admin.approved"
		}
		return adminText(actx, p) + "\n\n" + lang.T(actx, verdict, kitlang.V{"who": who})
	}, n.b.log)
}

// decidedForPayer turns «رسید دریافت شد» into the decision.
func (b *Bot) decidedForPayer(ctx context.Context, m paymsg.Message, p store.Payment, approved bool) {
	key := "receipt.rejected"
	if approved {
		key = "receipt.approved"
	}
	ctx = b.about(ctx, m.ChatID)
	values := b.values(ctx, m.ChatID, bottext.Values{"payment": p.Code})
	err := b.words.Send(ctx, key, b.words.Values(ctx, m.ChatID, values), func(html string) error {
		return b.tg.EditMessageText(ctx, m.ChatID, m.MessageID, html, paymsg.NoButtons())
	})
	if err != nil {
		b.log.Info("payer not told", "payment", p.ID, "err", err)
	}
}

// onDecision: pa:a:<payment> approve, pa:r:<payment> reject — admins only.
func (b *Bot) onDecision(r req, p []string) {
	if len(p) < 3 || !b.mayWrite(r.ctx, r.user, admin.Payments) {
		return
	}
	id := num(p, 2)
	var changed bool
	var err error
	switch p[1] {
	case "a":
		_, changed, err = b.sales.Approve(r.ctx, id, r.user)
	case "r":
		_, changed, err = b.sales.Reject(r.ctx, id, r.user)
	default:
		return
	}
	switch {
	case err == nil && changed:
	case err == nil, errors.Is(err, store.ErrConflict):
		_ = b.tg.AnswerCallbackQuery(r.ctx, r.cbID, lang.T(r.ctx, "toast.decided"), true)
	default: // nothing was written: the admin must not read this as «already decided»
		b.log.Error("decision not recorded", "payment", id, "admin", r.user, "err", err)
		_ = b.tg.AnswerCallbackQuery(r.ctx, r.cbID, lang.T(r.ctx, "toast.decision_failed"), true)
	}
}
