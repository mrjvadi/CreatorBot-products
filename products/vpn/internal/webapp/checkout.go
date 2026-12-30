package webapp

// The ways of paying that go through a provider: its page, a wallet address,
// «I have paid» and the transaction hash.

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

type addressPayment struct {
	PaymentID int64  `json:"payment_id"`
	Code      string `json:"code"`
	Method    string `json:"method"`
	Address   string `json:"address"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
}

// methodLabels are the bot's own buttons for its ways of paying; any other way
// carries the provider's name.
var methodLabels = map[string]string{ //nolint:gochecknoglobals // a fixed table
	payments.KindWallet: "pay.wallet", payments.KindCard: "pay.by_card", payments.KindStars: "pay.stars",
}

// methods are the ways the order can be paid now, as the page draws them.
func (a *app) methods(ctx context.Context, o store.Order) ([]methodView, error) {
	offer, err := a.Sales.Offer(ctx, o)
	if err != nil {
		return nil, err
	}
	out := []methodView{}
	for _, w := range offer.Ways {
		key := methodLabels[w.Kind]
		if o.Amount == 0 {
			key = "pay.confirm"
		}
		var label string
		if key != "" {
			label, _ = a.Words.Label(ctx, key)
		} else {
			label = sales.MethodName(ctx, w.Kind, w.Label)
		}
		out = append(out, methodView{ID: w.Kind, Kind: w.Kind, Label: label, Note: w.Note})
	}
	return out, nil
}

func (a *app) payOther(c *call, o store.Order, kind string) {
	got, err := a.Sales.Pay(c.ctx, o.ID, c.user, kind)
	if err != nil {
		a.refused(c, "payment", err)
		return
	}
	asked := got.Opening.Payment
	switch {
	case got.Held():
		a.answerPay(c, o.ID, payAnswer{Type: payDone, Result: "held"})
	case got.Paid():
		a.answerPay(c, o.ID, payAnswer{Type: payDone, Result: "done"})
	case got.URL != "":
		a.answerPay(c, o.ID, payAnswer{Type: payPage, PaymentID: got.Payment.ID, PageURL: got.URL})
	case got.Address != "":
		a.answerPay(c, o.ID, payAnswer{Type: payAddress, Address: &addressPayment{PaymentID: got.Payment.ID, Code: got.Payment.Code,
			Method: sales.MethodName(c.ctx, kind, ""), Address: got.Address, Amount: asked.Asked, Currency: asked.AskedCurrency}})
	default:
		a.fail(c, http.StatusUnprocessableEntity, "method_off")
	}
}

// check is «I have paid»: the provider is asked and the order comes back as it
// now is.
func (a *app) check(c *call) {
	id, ok := a.id(c)
	if !ok {
		return
	}
	// Money found is followed through even if the page goes away.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), paidWait)
	defer cancel()
	c.ctx = ctx
	p, err := a.Sales.CheckPayment(ctx, id, c.user)
	// asked a moment ago: what is known now is the answer
	if err != nil && !errors.Is(err, sales.ErrPayBusy) {
		a.refused(c, "payment check", err)
		return
	}
	a.answerPaymentOrder(c, p)
}

func (a *app) hash(c *call) {
	var in struct {
		Hash string `json:"hash"`
	}
	id, ok := a.id(c)
	if !ok || !a.body(c, &in) {
		return
	}
	ctx, cancel := context.WithDeadline(context.WithoutCancel(c.ctx), time.Now().Add(paidWait))
	defer cancel()
	c.ctx = ctx
	p, err := a.Sales.SubmitHash(ctx, id, c.user, in.Hash)
	switch {
	case errors.Is(err, sales.ErrDuplicate):
		a.fail(c, http.StatusConflict, "hash_used")
		return
	case err != nil:
		a.refused(c, "transaction hash", err)
		return
	}
	a.Bot.ReceiptReceived(ctx, c.user, p)
	a.answerPaymentOrder(c, p)
}

func (a *app) answerPaymentOrder(c *call, p store.Payment) {
	o, err := a.Store.Order(c.ctx, p.OrderID)
	if err != nil {
		a.broken(c, "order", err)
		return
	}
	a.answerOrder(c, o)
}
