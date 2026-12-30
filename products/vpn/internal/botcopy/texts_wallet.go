package botcopy

import "github.com/mrjvadi/products/kit/bottext"

func walletTexts() []bottext.Text {
	amount := money("amount")
	return []bottext.Text{
		require(filed(groupWallet, "wallet.home"), "balance"),
		filed(groupWallet, "wallet.topup_ask",
			words("currency", 32)),
		require(filed(groupWallet, "wallet.min", amount), "amount"),
		filed(groupWallet, "wallet.not_number"),
		filed(groupWallet, "wallet.bad_amount"),
		filed(groupWallet, "wallet.ledger"),
		filed(groupWallet, "wallet.no_ledger"),
		require(filed(groupWallet, "wallet.charged", amount), "amount"),
		require(filed(groupWallet, "wallet.order_closed", amount), "amount"),
		require(filed(groupWallet, "wallet.refunded", amount), "amount"),
		filed(groupWallet, "referral.off"),
		require(filed(groupWallet, "referral.card",
			words("percent", 16), code("link", 200), number("invited")), "link"),
		require(filed(groupWallet, "referral.earned", amount), "amount"),
	}
}
