package botcopy

import "github.com/mrjvadi/products/kit/bottext"

func buyTexts() []bottext.Text {
	bounds := []bottext.Var{number("min"), number("max")}
	return []bottext.Text{
		filed(groupBuy, "buy.locations"),
		filed(groupBuy, "buy.no_locations"),
		filed(groupBuy, "buy.products"),
		filed(groupBuy, "buy.no_products"),
		filed(groupBuy, "buy.unavailable"),
		filed(groupBuy, "custom.off"),
		require(filed(groupBuy, "custom.ask_gb", bounds...), "min", "max"),
		require(filed(groupBuy, "custom.ask_days", bounds...), "min", "max"),
		require(filed(groupBuy, "custom.range", bounds...), "min", "max"),
		filed(groupBuy, "custom.no_stock"),
		filed(groupBuy, "custom.not_sold"),
		filed(groupBuy, "trial.done"),
		filed(groupBuy, "trial.used"),
		filed(groupBuy, "trial.off"),
		filed(groupBuy, "trial.no_stock"),
		filed(groupBuy, "trial.failed"),
	}
}

func orderTexts() []bottext.Text {
	title := value("title", "order_title", bottext.KindText, 160)
	service := words("service", 128)
	return []bottext.Text{
		require(filed(groupBuy, "order.summary", title, money("amount")), "amount"),
		require(filed(groupBuy, "order.discounted",
			money("price"), money("discount"),
			code("code", 64)), "discount"),
		filed(groupBuy, "order.balance"),
		filed(groupBuy, "order.balance_short"),
		filed(groupBuy, "order.no_method"),
		filed(groupBuy, "order.title_buy", service),
		filed(groupBuy, "order.title_renew"),
		filed(groupBuy, "order.title_volume", words("volume", 64)),
		filed(groupBuy, "order.title_days", words("days", 64)),
		filed(groupBuy, "order.title_move"),
		filed(groupBuy, "order.title_topup"),
	}
}
