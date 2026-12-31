package bot

import (
	"fmt"
	"strings"
	"time"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/i18n"
	"github.com/mrjvadi/products/shop-support/internal/ports"
)

// Button helpers: short verb labels, navigation row always last,
// at most 2 buttons per row for long labels (UX §2).
func homeBtn(lang i18n.Lang) ports.Button {
	return ports.Button{Text: i18n.T(lang, "btn.home"), Callback: cb("home")}
}

func backBtn(lang i18n.Lang, target string, args ...string) ports.Button {
	return ports.Button{Text: i18n.T(lang, "btn.back"), Callback: cb(target, args...)}
}

func (b *Bot) simple(lang i18n.Lang, key string, nav ...ports.Button) ports.Message {
	return ports.Message{Text: i18n.T(lang, key), Keyboard: [][]ports.Button{nav}}
}

func (b *Bot) homeView(u Update, sess *session) ports.Message {
	lang := sess.lang
	set := b.Svc.Settings(u.InstanceID)
	welcome := set.Appearance.WelcomeFA
	if lang == i18n.EN {
		welcome = set.Appearance.WelcomeEN
	}
	if welcome == "" {
		welcome = i18n.T(lang, "home.body")
	}
	return ports.Message{
		Text: i18n.T(lang, "home.title") + "\n" + welcome,
		Keyboard: [][]ports.Button{
			{{Text: i18n.T(lang, "btn.products"), Callback: cb("cats"), Style: "primary"}},
			{{Text: i18n.T(lang, "btn.search"), Callback: cb("search")},
				{Text: i18n.T(lang, "btn.cart"), Callback: cb("cart")}},
			{{Text: i18n.T(lang, "btn.orders"), Callback: cb("orders")},
				{Text: i18n.T(lang, "btn.support"), Callback: cb("support")}},
			{{Text: i18n.T(lang, "btn.lang"), Callback: cb("lang")}},
		},
	}
}

func (b *Bot) categoriesView(u Update, sess *session) ports.Message {
	lang := sess.lang
	cats := b.Svc.Categories(u.InstanceID)
	products := b.Svc.Products(u.InstanceID, "", true)
	if len(products) == 0 {
		return b.simple(lang, "cats.empty", homeBtn(lang))
	}
	var rows [][]ports.Button
	for _, c := range cats {
		title := c.TitleFA
		if lang == i18n.EN && c.TitleEN != "" {
			title = c.TitleEN
		}
		rows = append(rows, []ports.Button{{Text: title, Callback: cb("cat", c.ID, "0")}})
	}
	if len(cats) == 0 { // uncategorized shop: straight to the list
		return b.productsView(u, sess, "all", 0)
	}
	rows = append(rows, []ports.Button{homeBtn(lang)})
	return ports.Message{Text: i18n.T(lang, "cats.title"), Keyboard: rows}
}

func (b *Bot) productsView(u Update, sess *session, categoryID string, page int) ports.Message {
	lang := sess.lang
	cat := categoryID
	if cat == "all" {
		cat = ""
	}
	products := b.Svc.Products(u.InstanceID, cat, true)
	if len(products) == 0 {
		return b.simple(lang, "cats.empty", backBtn(lang, "cats"), homeBtn(lang))
	}
	pages := (len(products) + pageSize - 1) / pageSize
	if page < 0 {
		page = 0
	}
	if page >= pages {
		page = pages - 1
	}
	var rows [][]ports.Button
	for _, p := range products[page*pageSize : min(len(products), (page+1)*pageSize)] {
		label := fmt.Sprintf("%s — %s", p.Title(string(lang)), i18n.Money(lang, p.Price, p.Currency))
		rows = append(rows, []ports.Button{{Text: label, Callback: cb("prod", p.ID)}})
	}
	if pages > 1 {
		var nav []ports.Button
		if page > 0 {
			nav = append(nav, ports.Button{Text: i18n.T(lang, "btn.prev"), Callback: cb("cat", categoryID, fmt.Sprint(page-1))})
		}
		if page < pages-1 {
			nav = append(nav, ports.Button{Text: i18n.T(lang, "btn.next"), Callback: cb("cat", categoryID, fmt.Sprint(page+1))})
		}
		rows = append(rows, nav)
	}
	rows = append(rows, []ports.Button{backBtn(lang, "cats"), homeBtn(lang)})
	return ports.Message{Text: i18n.T(lang, "btn.products"), Keyboard: rows}
}

func (b *Bot) productView(u Update, sess *session, productID string) (ports.Message, bool) {
	lang := sess.lang
	p, err := b.Svc.Product(u.InstanceID, productID)
	if err != nil || p.Status != domain.StatusPublished {
		return ports.Message{}, false
	}
	stock := b.Svc.EffectiveStock(p)
	stockText := i18n.T(lang, "stock.unlimited")
	if stock == 0 {
		stockText = i18n.T(lang, "stock.out")
	} else if stock > 0 {
		stockText = fmt.Sprint(stock)
	}
	desc := p.DescFA
	if lang == i18n.EN && p.DescEN != "" {
		desc = p.DescEN
	}
	text := p.Title(string(lang)) + "\n" + i18n.Money(lang, p.Price, p.Currency) +
		"\n" + i18n.T(lang, "product.stock", stockText)
	if desc != "" {
		text += "\n\n" + desc
	}
	var rows [][]ports.Button
	if stock != 0 {
		rows = append(rows, []ports.Button{{
			Text: i18n.T(lang, "btn.add_cart"), Callback: cb("add", p.ID), Style: "primary",
		}})
	}
	rows = append(rows, []ports.Button{backBtn(lang, "cats"), homeBtn(lang)})
	return ports.Message{Text: text, Keyboard: rows}, true
}

func (b *Bot) cartView(u Update, sess *session) ports.Message {
	lang := sess.lang
	lines, total, currency := b.Svc.Cart(u.InstanceID, u.UserID)
	if len(lines) == 0 {
		return ports.Message{Text: i18n.T(lang, "cart.empty"),
			Keyboard: [][]ports.Button{
				{{Text: i18n.T(lang, "btn.continue_shopping"), Callback: cb("cats"), Style: "primary"}},
				{homeBtn(lang)},
			}}
	}
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, "cart.title") + "\n")
	var rows [][]ports.Button
	for _, l := range lines {
		fmt.Fprintf(&sb, "• %s ×%d — %s\n", l.Product.Title(string(lang)), l.Qty,
			i18n.Money(lang, l.LineSum, l.Product.Currency))
		rows = append(rows,
			[]ports.Button{{Text: fmt.Sprintf("%s ×%d", l.Product.Title(string(lang)), l.Qty), Callback: cb("prod", l.Product.ID)}},
			[]ports.Button{
				{Text: i18n.T(lang, "btn.qty_minus"), Callback: cb("dec", l.Product.ID)},
				{Text: i18n.T(lang, "btn.qty_plus"), Callback: cb("inc", l.Product.ID)},
			},
			[]ports.Button{{Text: i18n.T(lang, "btn.remove"), Callback: cb("del", l.Product.ID)}},
		)
	}
	sb.WriteString(i18n.T(lang, "cart.total", i18n.Money(lang, total, currency)))
	rows = append(rows,
		[]ports.Button{{Text: i18n.T(lang, "btn.checkout"), Callback: cb("checkout"), Style: "primary"}},
		[]ports.Button{{Text: i18n.T(lang, "btn.continue_shopping"), Callback: cb("cats")},
			{Text: i18n.T(lang, "btn.clear_cart"), Callback: cb("clearcart")}},
		[]ports.Button{homeBtn(lang)})
	return ports.Message{Text: sb.String(), Keyboard: rows}
}

// checkoutView is the explicit confirmation step before any order exists
// (UX §5): full summary + confirm/cancel, single-use expiring nonce, and
// the confirmed total locked in the session.
func (b *Bot) checkoutView(u Update, sess *session) ports.Message {
	lang := sess.lang
	lines, total, currency := b.Svc.Cart(u.InstanceID, u.UserID)
	if len(lines) == 0 {
		return b.simple(lang, "cart.empty", backBtn(lang, "cats"), homeBtn(lang))
	}
	sess.confirmNonce = newNonce()
	sess.nonceExpiry = b.now().Add(5 * time.Minute)
	sess.confirmTotal, sess.confirmCurr = total, currency
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, "checkout.title") + "\n")
	for _, l := range lines {
		fmt.Fprintf(&sb, "• %s ×%d — %s\n", l.Product.Title(string(lang)), l.Qty,
			i18n.Money(lang, l.LineSum, l.Product.Currency))
	}
	sb.WriteString(i18n.T(lang, "cart.total", i18n.Money(lang, total, currency)))
	sb.WriteString("\n\n" + i18n.T(lang, "checkout.note"))
	return ports.Message{
		Text: sb.String(),
		Keyboard: [][]ports.Button{
			{{Text: i18n.T(lang, "btn.confirm_amt", i18n.Money(lang, total, currency)), Callback: cb("confirm", sess.confirmNonce), Style: "primary"}},
			{{Text: i18n.T(lang, "btn.cancel"), Callback: cb("cart")}, homeBtn(lang)},
		},
	}
}

func (b *Bot) ordersView(u Update, sess *session) ports.Message {
	lang := sess.lang
	orders := b.Svc.Orders(u.InstanceID, u.UserID)
	if len(orders) == 0 {
		return b.simple(lang, "orders.empty", homeBtn(lang))
	}
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, "orders.title") + "\n")
	var rows [][]ports.Button
	for _, o := range orders[:min(len(orders), pageSize)] {
		status := i18n.T(lang, "status."+o.Status)
		fmt.Fprintf(&sb, "• %s — %s — %s\n", o.ID, i18n.Money(lang, o.Total, o.Currency), status)
		if o.Status == domain.OrderPendingPayment {
			rows = append(rows, []ports.Button{{
				Text:     i18n.T(lang, "btn.resume_pay", i18n.Money(lang, o.Total, o.Currency)),
				Callback: cb("resume", o.ID), Style: "primary",
			}})
		}
	}
	rows = append(rows, []ports.Button{homeBtn(lang)})
	return ports.Message{Text: sb.String(), Keyboard: rows}
}

func (b *Bot) supportView(u Update, sess *session) ports.Message {
	lang := sess.lang
	tickets := b.Svc.Tickets(u.InstanceID, u.UserID)
	var sb strings.Builder
	sb.WriteString(i18n.T(lang, "support.title") + "\n" + i18n.T(lang, "support.hint"))
	for _, t := range tickets[:min(len(tickets), pageSize)] {
		fmt.Fprintf(&sb, "\n• %s — %s — %s", t.ID, t.Subject, i18n.T(lang, "ticket.status."+t.Status))
	}
	return ports.Message{
		Text: sb.String(),
		Keyboard: [][]ports.Button{
			{{Text: i18n.T(lang, "btn.new_ticket"), Callback: cb("ticket_new"), Style: "primary"}},
			{homeBtn(lang)},
		},
	}
}

// searchView filters published products by title (fa/en, case-insensitive).
// Price/stock are re-read from the store; the query never carries a price.
func (b *Bot) searchView(u Update, sess *session, query string) ports.Message {
	lang := sess.lang
	q := strings.ToLower(strings.TrimSpace(query))
	var rows [][]ports.Button
	for _, p := range b.Svc.Products(u.InstanceID, "", true) {
		if strings.Contains(strings.ToLower(p.TitleFA), q) || strings.Contains(strings.ToLower(p.TitleEN), q) {
			label := fmt.Sprintf("%s — %s", p.Title(string(lang)), i18n.Money(lang, p.Price, p.Currency))
			rows = append(rows, []ports.Button{{Text: label, Callback: cb("prod", p.ID)}})
			if len(rows) == pageSize {
				break
			}
		}
	}
	if len(rows) == 0 {
		return ports.Message{Text: i18n.T(lang, "search.empty", query),
			Keyboard: [][]ports.Button{
				{{Text: i18n.T(lang, "btn.search"), Callback: cb("search"), Style: "primary"}},
				{{Text: i18n.T(lang, "btn.products"), Callback: cb("cats")}},
				{homeBtn(lang)},
			}}
	}
	rows = append(rows, []ports.Button{homeBtn(lang)})
	return ports.Message{Text: i18n.T(lang, "search.results", query), Keyboard: rows}
}
