package bot_test

import (
	"testing"

	"github.com/mrjvadi/products/guardian/internal/bot"
)

func TestBotLink(t *testing.T) {
	for in, want := range map[[2]string]string{
		{"x_bot", ""}:         "https://t.me/x_bot",
		{"x_bot", "a-b_C"}:    "https://t.me/x_bot?start=a-b_C",
		{"x_bot", "GT1abc_-"}: "https://t.me/x_bot?start=GT1abc_-",
	} {
		if got := bot.BotLink(in[0], in[1]); got != want {
			t.Errorf("%v: %s", in, got)
		}
	}
}
