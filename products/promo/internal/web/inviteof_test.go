package web_test

import "github.com/mrjvadi/products/promo/internal/store"

func inviteOf(ad int, bot string) store.Invite {
	return store.Invite{Ad: int32(ad), Bot: bot, Name: "p1b1", URL: "https://t.me/+p1b1"}
}
