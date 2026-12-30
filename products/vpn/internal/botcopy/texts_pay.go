package botcopy

import "github.com/mrjvadi/products/kit/bottext"

func payTexts() []bottext.Text {
	payment := code("payment", 12)
	title := value("title", "order_title", bottext.KindText, 160)
	return []bottext.Text{
		require(filed(groupPay, "pay.card",
			payment, money("amount"), code("card", 200), words("holder", 200)), "amount", "card"),
		require(filed(groupPay, "pay.gateway", payment, money("amount"), words("method", 64)), "amount"),
		require(filed(groupPay, "pay.address", payment, money("amount"), code("address", 128), words("method", 64)),
			"amount", "address"),
		filed(groupPay, "pay.hash_bad"),
		filed(groupPay, "pay.hash_used"),
		filed(groupPay, "pay.hash_received", payment),
		filed(groupPay, "pay.confirmed", payment),
		filed(groupPay, "pay.refused", payment),
		filed(groupPay, "pay.held", payment),
		filed(groupPay, "pay.failed"),
		filed(groupPay, "pay.method_off"),
		filed(groupPay, "pay.gateway_down"),
		filed(groupPay, "pay.card_off"),
		filed(groupPay, "pay.stars_off"),
		filed(groupPay, "pay.invoice_title", title),
		filed(groupPay, "pay.invoice_text", title),
		filed(groupPay, "pay.invoice_failed"),
		filed(groupPay, "pay.invoice_expired"),
		filed(groupPay, "pay.working"),
		filed(groupPay, "pay.done"),
		filed(groupPay, "pay.closed"),
		filed(groupPay, "pay.already"),
		filed(groupPay, "pay.refunded"),
		filed(groupPay, "pay.waiting"),
		filed(groupPay, "broadcast.received"),
		filed(groupPay, "receipt.none"),
		filed(groupPay, "receipt.duplicate"),
		filed(groupPay, "receipt.received", payment),
		filed(groupPay, "receipt.approved", payment),
		filed(groupPay, "receipt.rejected", payment),
	}
}

func codeTexts() []bottext.Text {
	return []bottext.Text{
		filed(groupPay, "code.ask"),
		filed(groupPay, "code.too_many"),
		filed(groupPay, "code.closed"),
		filed(groupPay, "code.used_up"),
		filed(groupPay, "code.per_user"),
		filed(groupPay, "code.min_order"),
		filed(groupPay, "code.not_here"),
		filed(groupPay, "code.invalid"),
	}
}
