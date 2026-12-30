package botcopy

import "github.com/mrjvadi/products/kit/bottext"

func startTexts() []bottext.Text {
	return []bottext.Text{
		filed(groupStart, "welcome"),
		require(filed(groupStart, "home.announcement", words("announcement", 200)), "announcement"),
		filed(groupStart, "support"),
		naming(filed(groupStart, "faq"), "menu.buy", "menu.services"),
		require(filed(groupStart, "error.oops", code("code", 64)), "code"),
		filed(groupStart, "error.gone"),
		filed(groupStart, "language"),
	}
}
