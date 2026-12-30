package linkapi_test

import "github.com/mrjvadi/products/promo/internal/store"

func storeInvite(ad int32, bot string) store.Invite {
	return store.Invite{Ad: ad, Bot: bot, Name: "p1b1", URL: "https://t.me/+p1b1"}
}
