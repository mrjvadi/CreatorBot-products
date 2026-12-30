package bot

// The ways an order is paid through the shared payment engine: the method
// buttons, a gateway's page, a wallet address and «I have paid».

import (
	"context"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// shortLabel is the longest button label that shares its row with another.
const shortLabel = 16

// payButtons adds the ways to pay an order, or the single «confirm» of a free
// one, and returns the lines that belong under the summary.
func (b *Bot) payButtons(r req, kb *bottext.Keyboard, o store.Order, offer sales.Offer, bal int64) []part {
	if o.Amount == 0 {
		kb.Row(styled(b.btn(r.ctx, "pay.confirm", fmt.Sprintf("y:w:%d", o.ID)), botkit.StyleSuccess))
		return nil
	}
	var lines []part
	switch {
	case offer.Has(payments.KindWallet):
		lines = append(lines, say("order.balance", "balance", texts.Money(r.ctx, bal, o.Currency)))
	case offer.WalletShort:
		lines = append(lines, say("order.balance_short", "balance", texts.Money(r.ctx, bal, o.Currency)))
	}
	var row []bottext.Slot
	flush := func() {
		kb.Row(row...)
		row = nil
	}
	for _, w := range offer.Ways {
		slot := b.waySlot(r.ctx, o.ID, w)
		if utf8.RuneCountInString(slot.Button.Text) > shortLabel {
			flush()
			kb.Row(slot)
			continue
		}
		if row = append(row, slot); len(row) == 2 {
			flush()
		}
	}
	flush()
	if len(offer.Ways) == 0 {
		lines = append(lines, say("order.no_method"))
	}
	return lines
}

// waySlot is the button of one way of paying: the bot's own buttons for the
// wallet, the card and Stars, the provider's name for the others.
func (b *Bot) waySlot(ctx context.Context, order int64, w sales.Way) bottext.Slot {
	switch w.Kind {
	case payments.KindWallet:
		return styled(b.btn(ctx, "pay.wallet", fmt.Sprintf("y:w:%d", order)), botkit.StyleSuccess)
	case payments.KindCard:
		return b.btn(ctx, "pay.by_card", fmt.Sprintf("y:c:%d", order))
	case payments.KindStars:
		return b.btn(ctx, "pay.stars", fmt.Sprintf("y:s:%d", order))
	}
	return listed(sales.MethodName(ctx, w.Kind, w.Label), fmt.Sprintf("y:g:%d:%s", order, w.Kind))
}

// payOther opens a gateway's page or a wallet address.
func (b *Bot) payOther(r req, o store.Order, kind string) {
	c, err := b.sales.Pay(r.ctx, o.ID, r.user, kind)
	back := b.backKb(r.ctx, "", fmt.Sprintf("y:b:%d", o.ID))
	switch {
	case errors.Is(err, sales.ErrMethodOff):
		b.show(r, back, say("pay.method_off"))
	case errors.Is(err, sales.ErrGatewayDown):
		b.show(r, back, say("pay.gateway_down"))
	case errors.Is(err, sales.ErrPayBusy):
		b.show(r, back, say("pay.working"))
	case errors.Is(err, store.ErrConflict):
		b.show(r, b.mineKb(r.ctx, ""), say("pay.already"))
	case err != nil:
		b.oops(r, err)
	case c.Held():
		b.show(r, b.homeKb(r.ctx, ""), say("pay.held", "payment", c.Payment.Code))
	case c.Paid():
		b.show(r, b.mineKb(r.ctx, "done"), say("pay.done"))
	case c.URL != "":
		b.gatewayScreen(r, o, c)
	case c.Address != "":
		b.addressScreen(r, o, c)
	default:
		b.show(r, back, say("pay.method_off"))
	}
}

// asked is what the payer is asked, which a fee may make more than the price.
func asked(ctx context.Context, c sales.Checkout) string {
	return texts.Money(ctx, c.Opening.Payment.Asked, c.Opening.Payment.AskedCurrency)
}

func (b *Bot) gatewayScreen(r req, o store.Order, c sales.Checkout) {
	open := b.btn(r.ctx, "pay.open", "")
	if open.Button.Text != "" {
		open.Button = tg.InlineKeyboardButton{Text: open.Button.Text, URL: c.URL, Style: botkit.StyleSuccess}
	}
	kb := bottext.NewKeyboard("pay_page").Row(open)
	kb.Row(b.btn(r.ctx, "pay.check", fmt.Sprintf("y:q:%d", c.Payment.ID)))
	kb.Row(b.btn(r.ctx, "nav.back", fmt.Sprintf("y:b:%d", o.ID)), b.btn(r.ctx, "pay.cancel", fmt.Sprintf("y:x:%d", o.ID)))
	b.show(r, kb, say("pay.gateway", "payment", c.Payment.Code, "amount", asked(r.ctx, c),
		"method", sales.MethodName(r.ctx, c.Payment.Kind, "")))
}

func (b *Bot) addressScreen(r req, o store.Order, c sales.Checkout) {
	kb := kbOf("pay_address", b.btn(r.ctx, "pay.cancel", fmt.Sprintf("y:x:%d", o.ID)))
	b.show(r, kb, say("pay.address", "payment", c.Payment.Code, "amount", asked(r.ctx, c),
		"address", c.Address, "method", sales.MethodName(r.ctx, c.Payment.Kind, "")))
	// the next message is this payment's transaction, until the step is left
	if err := b.flows.Set(r.ctx, r.user, flowHash, c.Payment.ID); err != nil {
		b.log.Warn("payment step not kept", "payment", c.Payment.ID, "err", err)
	}
}

// onHash reads the transaction of a wallet-address payment.
func (b *Bot) onHash(r req, f botkit.Flow, text string) {
	var id int64
	if f.Decode(&id) != nil {
		b.home(r)
		return
	}
	p, err := b.sales.SubmitHash(r.ctx, id, r.user, text)
	switch {
	case errors.Is(err, sales.ErrBadHash):
		b.show(r, nil, say("pay.hash_bad"))
	case errors.Is(err, sales.ErrDuplicate):
		b.show(r, nil, say("pay.hash_used"))
	case errors.Is(err, sales.ErrNotYours):
		_ = b.flows.Clear(r.ctx, r.user)
		b.show(r, b.homeKb(r.ctx, ""), say("pay.closed"))
	case err != nil:
		b.oops(r, err)
	default:
		_ = b.flows.Clear(r.ctx, r.user)
		b.receiptReceived(r.ctx, r.chat, 0, p)
	}
}

// checkPaid is «I have paid» on a gateway's screen. Nothing seen yet keeps the
// screen and says so in a notice.
func (b *Bot) checkPaid(r req, payment int64) {
	p, err := b.sales.CheckPayment(r.ctx, payment, r.user)
	toast := func(key string) {
		if err := b.tg.AnswerCallbackQuery(r.ctx, r.cbID, lang.T(r.ctx, key), true); err != nil {
			b.log.Info("payment notice not shown", "payment", payment, "err", err)
		}
	}
	switch {
	case errors.Is(err, sales.ErrNotYours):
		b.gone(r)
	case errors.Is(err, sales.ErrPayBusy):
		toast("toast.pay_busy")
	case err != nil:
		b.oops(r, err)
	case p.Status == store.PayApproved:
		b.show(r, b.mineKb(r.ctx, "done"), say("pay.done"))
	case p.Status == store.PayRejected:
		b.show(r, b.backKb(r.ctx, "", fmt.Sprintf("y:b:%d", p.OrderID)), say("pay.failed"))
	default:
		toast("toast.pay_waiting")
	}
}
