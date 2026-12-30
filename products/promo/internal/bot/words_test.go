package bot_test

import (
	"github.com/mrjvadi/products/promo/internal/lang"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// fa is what the bot says in Persian, its language when nothing is set.
var fa = func() texts.Printer {
	b, err := lang.New(nil)
	if err != nil {
		panic(err)
	}
	return b.Printer("fa")
}()
