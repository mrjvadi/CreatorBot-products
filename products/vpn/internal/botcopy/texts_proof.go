package botcopy

import (
	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/products/kit/bottext"
)

// proofTexts ask about a photo sent outside the payment step.
func proofTexts() []bottext.Text {
	payment := code("payment", 12)
	return []bottext.Text{
		filed(groupPay, "receipt.ask", payment, money("amount")),
		filed(groupPay, "receipt.declined", payment),
		filed(groupPay, "receipt.send"),
	}
}

func proofScreens() []bottext.Screen {
	yes := button("receipt.yes", "")
	yes.Fixed, yes.Why = true, bottext.LockPay
	no := button("receipt.no", "receipt_declined")
	no.Fixed, no.Why = true, bottext.LockPay
	yes.Style = botkit.StyleSuccess
	return []bottext.Screen{
		screen("receipt_ask", "receipt.ask", row(yes), row(no)),
		screen("receipt_declined", "receipt.declined", row(button("receipt.have", "receipt_send")), row(home())),
		screen("receipt_send", "receipt.send", row(home())),
	}
}
