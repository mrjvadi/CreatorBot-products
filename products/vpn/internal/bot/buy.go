package bot

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// onBuy: b:l (locations)  b:p:<loc> (products)  b:c:<loc>:<product> (choose).
// A composed plan starts with cu:<loc>.
func (b *Bot) onBuy(r req, p []string) {
	switch {
	case len(p) >= 2 && p[1] == "p":
		b.buyProducts(r, int(num(p, 2)))
	case len(p) >= 4 && p[1] == "c":
		b.buyChoose(r, int(num(p, 2)), int(num(p, 3)))
	default:
		b.buyLocations(r)
	}
}

func (b *Bot) buyLocations(r req) {
	locs, err := b.sales.Locations(r.ctx)
	if err != nil {
		b.oops(r, err)
		return
	}
	if len(locs) == 0 {
		b.show(r, b.homeKb(r.ctx, ""), say("buy.no_locations"))
		return
	}
	kb := bottext.NewKeyboard("locations")
	for _, l := range locs {
		kb.Row(listed(l.Label, fmt.Sprintf("b:p:%d", l.ID)))
	}
	kb.Row(b.btn(r.ctx, "nav.home", "h"))
	b.show(r, kb, say("buy.locations"))
}

func (b *Bot) buyProducts(r req, loc int) {
	prods, err := b.sales.ProductsAt(r.ctx, loc)
	if err != nil {
		b.oops(r, err)
		return
	}
	custom := b.customButtonShown(r, loc)
	if len(prods) == 0 && !custom {
		b.show(r, b.backKb(r.ctx, "", "b:l"), say("buy.no_products"))
		return
	}
	kb := bottext.NewKeyboard("products")
	for _, p := range prods {
		label := fmt.Sprintf("%s — %s", p.Title, texts.Money(r.ctx, p.PriceMinor, p.Currency))
		kb.Row(listed(label, fmt.Sprintf("b:c:%d:%d", loc, p.ID)))
	}
	if custom {
		kb.Row(b.btn(r.ctx, "buy.custom", fmt.Sprintf("cu:%d", loc)))
	}
	kb.Row(b.btn(r.ctx, "nav.back", "b:l"))
	b.show(r, kb, say("buy.products"))
}

func (b *Bot) buyChoose(r req, loc, product int) {
	o, err := b.sales.StartBuy(r.ctx, r.user, product, loc, r.cbID)
	switch {
	case errors.Is(err, sales.ErrNoStock):
		b.show(r, b.backKb(r.ctx, "", "b:l"), say("buy.unavailable"))
	case err != nil:
		b.oops(r, err)
	default:
		b.showOrder(r, o)
	}
}

// onPay: y:w:<order> wallet, y:c card, y:s stars, y:k discount code, y:x cancel.
func (b *Bot) onPay(r req, p []string) {
	if len(p) < 3 {
		b.home(r)
		return
	}
	id := num(p, 2)
	if p[1] == "q" { // the number is a payment's
		b.checkPaid(r, id)
		return
	}
	o, err := b.st.Order(r.ctx, id)
	if err != nil || o.UserID != r.user {
		b.gone(r)
		return
	}
	if o.Status != store.OrderPending && p[1] != "x" {
		b.show(r, b.homeKb(r.ctx, ""), say("pay.closed"))
		return
	}
	switch p[1] {
	case "w":
		b.payWallet(r, o)
	case "c":
		b.payCard(r, o)
	case "s":
		b.payStars(r, o)
	case "g":
		if len(p) > 3 {
			b.payOther(r, o, p[3])
		}
	case "k":
		b.askCode(r, o)
	case "b":
		b.showOrder(r, o)
	case "x":
		_ = b.st.CancelOrder(r.ctx, id, r.user)
		b.home(r)
	}
}

func (b *Bot) payWallet(r req, o store.Order) {
	b.show(r, nil, say("pay.working"))
	_, err := b.sales.PayWithWallet(r.ctx, o.ID, r.user)
	switch {
	case err == nil:
		b.show(r, b.mineKb(r.ctx, "done"), say("pay.done"))
	case errors.Is(err, store.ErrInsufficient):
		b.showOrder(r, o)
	case errors.Is(err, store.ErrConflict):
		b.show(r, b.mineKb(r.ctx, ""), say("pay.already"))
	case errors.Is(err, sales.ErrWaiting):
		b.show(r, b.mineKb(r.ctx, ""), say("pay.waiting"))
	case errors.Is(err, sales.ErrRefunded):
		kb := kbOf("", b.btn(r.ctx, "menu.wallet", "w:h"), b.btn(r.ctx, "nav.home", "h"))
		b.show(r, kb, say("pay.refunded"))
	default:
		b.oops(r, err)
	}
}

func (b *Bot) payCard(r req, o store.Order) {
	p, card, err := b.sales.OpenCard(r.ctx, o.ID, r.user)
	switch {
	case errors.Is(err, sales.ErrCardOff):
		b.show(r, b.backKb(r.ctx, "", fmt.Sprintf("y:b:%d", o.ID)), say("pay.card_off"))
		return
	case err != nil:
		b.oops(r, err)
		return
	}
	kb := kbOf("card", b.btn(r.ctx, "pay.cancel", fmt.Sprintf("y:x:%d", o.ID)))
	b.show(r, kb, say("pay.card", "payment", p.Code, "amount", texts.Money(r.ctx, o.Amount, o.Currency),
		"card", card.Number, "holder", cmp.Or(card.Holder, "—")))
	// the next photo is this payment's receipt, until the step is left
	if err := b.flows.Set(r.ctx, r.user, flowReceipt, p.ID); err != nil {
		b.log.Warn("payment step not kept", "payment", p.ID, "err", err)
	}
}

func (b *Bot) payStars(r req, o store.Order) {
	p, err := b.sales.OpenStars(r.ctx, o.ID, r.user)
	switch {
	case errors.Is(err, sales.ErrStarsOff):
		b.show(r, b.homeKb(r.ctx, ""), say("pay.stars_off"))
		return
	case err != nil:
		b.oops(r, err)
		return
	}
	name, about := sales.InvoiceText(r.ctx, b.words, o)
	if err := b.tg.SendInvoice(r.ctx, r.chat, name, about, sales.InvoicePayload(p.ID), p.Stars); err != nil {
		b.log.Warn("invoice not sent", "payment", p.ID, "err", err)
		b.show(r, b.homeKb(r.ctx, ""), say("pay.invoice_failed"))
	}
}

// onTopupAmount reads the number of a «شارژ» question.
func (b *Bot) onTopupAmount(r req, _ botkit.Flow, text string) {
	amount, ok := parseAmount(text)
	cur, err := b.sales.PrimaryCurrency(r.ctx)
	if err != nil {
		b.oops(r, err)
		return
	}
	if !ok {
		b.show(r, nil, say("wallet.not_number"))
		return
	}
	_ = b.flows.Clear(r.ctx, r.user)
	o, err := b.sales.StartTopup(r.ctx, r.user, amount, cur, fmt.Sprintf("%d:%d", r.user, b.now().UnixNano()))
	switch {
	case errors.Is(err, sales.ErrAmount):
		b.show(r, b.homeKb(r.ctx, ""), say("wallet.bad_amount"))
	case err != nil:
		b.oops(r, err)
	default:
		b.showOrder(r, o)
	}
}

// digitValue reads one Latin, Persian or Arabic-Indic digit.
func digitValue(c rune) (int64, bool) {
	switch {
	case c >= '0' && c <= '9':
		return int64(c - '0'), true
	case c >= '۰' && c <= '۹':
		return int64(c - '۰'), true
	case c >= '٠' && c <= '٩':
		return int64(c - '٠'), true
	}
	return 0, false
}

// parseAmount reads a number in Persian or Latin digits, ignoring separators.
func parseAmount(s string) (int64, bool) {
	var n int64
	digits := 0
	for _, c := range s {
		if d, ok := digitValue(c); ok {
			n = n*10 + d
			digits++
			if digits > 13 {
				return 0, false
			}
			continue
		}
		if !strings.ContainsRune(",،٬ .", c) {
			return 0, false
		}
	}
	return n, digits > 0 && n > 0
}
