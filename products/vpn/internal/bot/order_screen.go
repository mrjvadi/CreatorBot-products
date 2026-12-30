package bot

import (
	"context"
	"fmt"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

// showOrder is the summary of an order and the ways to pay it.
func (b *Bot) showOrder(r req, o store.Order) {
	offer, err := b.sales.Offer(r.ctx, o)
	if err != nil {
		b.oops(r, err)
		return
	}
	bal, _ := b.st.WalletBalance(r.ctx, r.user, o.Currency)
	parts := []part{say("order.summary", "title", b.orderTitle(r.ctx, o), "amount", texts.Money(r.ctx, o.Amount, o.Currency))}
	if o.DiscountCode != "" {
		parts = append(parts, say("order.discounted", "price", texts.Money(r.ctx, o.BaseAmount, o.Currency),
			"code", o.DiscountCode, "discount", texts.Money(r.ctx, o.Discount, o.Currency)))
	}
	kb := bottext.NewKeyboard("order")
	parts = append(parts, b.payButtons(r, kb, o, offer, bal)...)
	if offered, err := b.sales.CodeOffered(r.ctx, o); err != nil {
		b.log.Warn("discount codes unreadable", "err", err)
	} else if offered {
		kb.Row(b.btn(r.ctx, "pay.code", fmt.Sprintf("y:k:%d", o.ID)))
	}
	kb.Row(b.btn(r.ctx, "pay.cancel", fmt.Sprintf("y:x:%d", o.ID)))
	b.show(r, kb, parts...)
}

// orderTitle is what an order is called, in plain words.
func (b *Bot) orderTitle(ctx context.Context, o store.Order) string {
	return sales.OrderTitle(ctx, b.words, o)
}
