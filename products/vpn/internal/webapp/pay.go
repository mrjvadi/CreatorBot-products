package webapp

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// What the answer of a payment asks the page to do.
const (
	payDone    = "done"
	payCard    = "card"
	payInvoice = "invoice_url"
	payPage    = "page_url"
	payAddress = "address"
)

type cardPayment struct {
	PaymentID int64      `json:"payment_id"`
	Code      string     `json:"code"`
	Number    string     `json:"number"`
	Holder    string     `json:"holder"`
	Bank      string     `json:"bank"`
	Amount    int64      `json:"amount"`
	Currency  string     `json:"currency"`
	Deadline  *time.Time `json:"deadline"`
}

type payAnswer struct {
	Type       string       `json:"type"`
	Order      orderView    `json:"order"`
	Result     string       `json:"result,omitempty"`
	Card       *cardPayment `json:"card,omitempty"`
	PaymentID  int64        `json:"payment_id,omitempty"`
	InvoiceURL string       `json:"invoice_url,omitempty"`
	PageURL    string       `json:"page_url,omitempty"`
	// Address is where a wallet-address payment is sent.
	Address *addressPayment `json:"address,omitempty"`
}

func (a *app) pay(c *call) {
	var in struct {
		Method string `json:"method_id"`
	}
	o, ok := a.ownOrder(c)
	if !ok || !a.body(c, &in) {
		return
	}
	if o.Status != store.OrderPending {
		// A wallet payment whose answer was lost: nothing is taken again.
		if in.Method == payments.KindWallet && (o.Status == store.OrderPaid || o.Status == store.OrderFulfilled) {
			a.answerPay(c, o.ID, payAnswer{Type: payDone, Result: "already"})
			return
		}
		a.fail(c, http.StatusConflict, "closed")
		return
	}
	if !a.offered(c, o, in.Method) {
		return
	}
	switch in.Method {
	case payments.KindWallet:
		a.payWallet(c, o)
	case payments.KindCard:
		a.payCard(c, o)
	case payments.KindStars:
		a.payStars(c, o)
	default:
		a.payOther(c, o, in.Method)
	}
}

// offered refuses a method the order is not offered now; false: answered.
func (a *app) offered(c *call, o store.Order, method string) bool {
	offer, err := a.Sales.Offer(c.ctx, o)
	if err != nil {
		a.broken(c, "payment methods", err)
		return false
	}
	if offer.Has(method) {
		return true
	}
	code := "method_off"
	if method == payments.KindWallet && offer.WalletShort {
		code = "insufficient"
	}
	a.fail(c, http.StatusUnprocessableEntity, code)
	return false
}

func (a *app) payWallet(c *call, o store.Order) {
	// Money once taken is followed through even if the page goes away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), paidWait)
	defer cancel()
	c.ctx = ctx
	_, err := a.Sales.PayWithWallet(ctx, o.ID, c.user)
	result := ""
	switch {
	case err == nil:
		result = "done"
	case errors.Is(err, sales.ErrWaiting):
		result = "waiting"
	case errors.Is(err, sales.ErrRefunded):
		result = "refunded"
	case errors.Is(err, store.ErrConflict):
		result = "already"
	case errors.Is(err, store.ErrInsufficient):
		a.fail(c, http.StatusUnprocessableEntity, "insufficient")
		return
	default:
		// The order stays paid and is finished later when the money was taken.
		if now, rerr := a.Store.Order(ctx, o.ID); rerr != nil || now.Status != store.OrderPaid {
			a.broken(c, "wallet payment", err)
			return
		}
		a.Log.Warn("paid order not finished yet", "order", o.ID, "err", err)
		result = "waiting"
	}
	a.answerPay(c, o.ID, payAnswer{Type: payDone, Result: result})
}

func (a *app) payCard(c *call, o store.Order) {
	p, card, err := a.Sales.OpenCard(c.ctx, o.ID, c.user)
	if err != nil {
		a.refused(c, "card payment", err)
		return
	}
	a.answerPay(c, o.ID, payAnswer{Type: payCard, Card: &cardPayment{PaymentID: p.ID, Code: p.Code, Number: card.Number,
		Holder: card.Holder, Bank: card.Bank, Amount: p.Amount, Currency: p.Currency}})
}

func (a *app) payStars(c *call, o store.Order) {
	p, err := a.Sales.OpenStars(c.ctx, o.ID, c.user)
	if err != nil {
		a.refused(c, "stars payment", err)
		return
	}
	name, about := sales.InvoiceText(c.ctx, a.Words, o)
	link, err := a.Invoices.CreateInvoiceLink(c.ctx, name, about, sales.InvoicePayload(p.ID), p.Stars)
	if err != nil {
		a.Log.Warn("invoice link not made", "payment", p.ID, "err", err)
		a.fail(c, http.StatusUnprocessableEntity, "invoice_failed")
		return
	}
	a.answerPay(c, o.ID, payAnswer{Type: payInvoice, PaymentID: p.ID, InvoiceURL: link})
}

// answerPay adds the order as it now is.
func (a *app) answerPay(c *call, order int64, out payAnswer) {
	o, err := a.Store.Order(c.ctx, order)
	if err != nil {
		a.broken(c, "order", err)
		return
	}
	v, ok := a.view(c, o)
	if !ok {
		return
	}
	out.Order = v
	a.ok(c, out)
}
