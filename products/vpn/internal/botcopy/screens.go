package botcopy

import (
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

func button(key, to string) bottext.Button {
	return bottext.Button{Key: key, Default: lang.Own.FA("button." + key), To: to}
}

// locked is a button its flow cannot work without, and why.
func locked(key, to string, why bottext.LockReason) bottext.Button {
	b := button(key, to)
	b.Fixed, b.Why = true, why
	return b
}

// sample is one row of a list the bot builds from its data.
func sample(id, to string) []bottext.Button {
	return []bottext.Button{{Key: "row", Default: lang.Own.FA("sample." + id), To: to, Data: true}}
}

func row(b ...bottext.Button) []bottext.Button { return b }

func screen(id, text string, rows ...[]bottext.Button) bottext.Screen {
	return bottext.Screen{ID: id, Text: text, Rows: rows}
}

func home() bottext.Button {
	return locked("nav.home", "home", bottext.LockBack)
}
func back() bottext.Button {
	return locked("nav.back", bottext.BackScreen, bottext.LockBack)
}

// Menu entries are the owner's to arrange or take off.
func buy() bottext.Button { return button("menu.buy", "locations") }
func services() bottext.Button {
	return button("menu.services", "services")
}
func renew() bottext.Button { return button("svc.renew", "order") }

// connect is the only way a customer gets the link and configs again.
func connect() bottext.Button {
	return locked("svc.connect", "connect", "")
}
func cancel() bottext.Button {
	return locked("pay.cancel", "home", bottext.LockPay)
}

// open lets an owner's button lead to a screen.
func open(s bottext.Screen) bottext.Screen {
	s.Target = lang.Own.FA("target." + s.ID)
	return s
}

func screens() []bottext.Screen {
	return append(shopScreens(), serviceScreens()...)
}

func shopScreens() []bottext.Screen {
	return []bottext.Screen{
		open(screen("home", "welcome",
			row(buy(), button("menu.web_app", "")), row(services(), button("menu.wallet", "wallet")),
			row(button("menu.trial", "trial"), button("menu.referral", "referral")),
			row(button("menu.support", "support"), button("menu.faq", "faq")),
			row(button("menu.language", "language")))),
		open(screen("support", "support", row(home()))),
		open(screen("faq", "faq", row(home()))),
		open(screen("locations", "buy.locations", sample("location", "products"), row(home()))),
		screen("products", "buy.products", sample("product", "order"),
			row(button("buy.custom", "custom")), row(back())),
		screen("custom", "custom.ask_gb", row(back())),
		screen("language", "language", row(home())),
		screen("order", "order.summary",
			row(locked("pay.confirm", "done", bottext.LockPay)),
			row(locked("pay.wallet", "done", bottext.LockPay)),
			row(locked("pay.by_card", "card", bottext.LockPay)),
			row(locked("pay.stars", "", bottext.LockPay)),
			sample("gateway", "pay_page"),
			row(button("pay.code", "code")), row(cancel())),
		screen("card", "pay.card", row(cancel())),
		screen("pay_page", "pay.gateway", row(locked("pay.open", "", bottext.LockPay)),
			row(locked("pay.check", "", bottext.LockPay)), row(back(), cancel())),
		screen("pay_address", "pay.address", row(cancel())),
		screen("code", "code.ask", row(back())),
		screen("broadcast_received", "broadcast.received"),
		screen("done", "pay.done", row(services(), home())),
		screen("trial", "trial.done", row(services(), home())),
		open(screen("wallet", "wallet.home",
			row(button("wallet.topup", "topup")), row(button("wallet.history", "ledger")), row(home()))),
		screen("topup", "wallet.topup_ask", row(back())),
		screen("ledger", "wallet.ledger", row(back())),
		open(screen("referral", "referral.card", row(home()))),
	}
}

func serviceScreens() []bottext.Screen {
	return []bottext.Screen{
		open(screen("services", "service.list", sample("service", "service"),
			row(button("list.prev", ""), button("list.next", "")), row(home()))),
		screen("no_services", "service.none", row(buy(), home())),
		screen("service", "service.card",
			row(connect(), renew()),
			row(button("svc.volume", "volume"), button("svc.days", "days")),
			row(button("svc.move", "move")), row(back())),
		screen("volume", "service.ask_volume", sample("volume", "order"), row(back())),
		screen("days", "service.ask_days", sample("days", "order"), row(back())),
		screen("move", "service.ask_location", sample("other_location", "order"), row(back())),
		screen("connect", "connect.link", row(services(), home())),
		screen("renewed", "done.renew", row(connect(), services())),
		screen("reminder", "remind.expiry", row(renew())),
	}
}
