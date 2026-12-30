package bot

import (
	"context"
	"errors"
	"fmt"
	"github.com/mrjvadi/products/kit/bottext"
	"slices"
	"unicode/utf16"

	"github.com/mrjvadi/platform-sdk-go/botkit"

	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/vpn/internal/botcopy"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/texts"
)

const pageSize = 8

func userMessage(chat, msg int64) paymsg.Message {
	return paymsg.Message{ChatID: chat, MessageID: msg, Role: paymsg.RoleUser}
}

// onMine: m:l:<page> list  m:v:<id> details  m:k links  m:r renew  m:g/m:G volume  m:d/m:D days  m:o/m:M location.
func (b *Bot) onMine(r req, p []string) {
	if len(p) < 2 {
		b.myServices(r, 0)
		return
	}
	id := num(p, 2)
	switch p[1] {
	case "l":
		b.myServices(r, int(num(p, 2)))
	case "v":
		b.serviceCard(r, id)
	case "k":
		b.serviceLinks(r, id)
	case "r":
		b.openOrder(r, func() (store.Order, error) { return b.sales.StartRenew(r.ctx, r.user, id, r.cbID) }, id)
	case "g":
		b.pickAmount(r, id, "G", "service.ask_volume", sales.VolumeOptions, func(n int) string { return texts.ExtraGigabytes(r.ctx, n) })
	case "G":
		gb := int(num(p, 3))
		b.openOrder(r, func() (store.Order, error) { return b.sales.StartExtraVolume(r.ctx, r.user, id, gb, r.cbID) }, id)
	case "d":
		b.pickAmount(r, id, "D", "service.ask_days", sales.DayOptions, func(n int) string { return texts.Days(r.ctx, n) })
	case "D":
		n := int(num(p, 3))
		b.openOrder(r, func() (store.Order, error) { return b.sales.StartExtraDays(r.ctx, r.user, id, n, r.cbID) }, id)
	case "o":
		b.pickLocation(r, id)
	case "M":
		to := int(num(p, 3))
		b.openOrder(r, func() (store.Order, error) { return b.sales.StartMove(r.ctx, r.user, id, to, r.cbID) }, id)
	}
}

func (b *Bot) myServices(r req, page int) {
	list, err := b.st.Services(r.ctx, store.ServiceFilter{User: r.user, Limit: 200})
	if err != nil {
		b.oops(r, err)
		return
	}
	if len(list) == 0 {
		kb := kbOf("no_services", styled(b.btn(r.ctx, "menu.buy", "b:l"), botkit.StylePrimary), b.btn(r.ctx, "nav.home", "h"))
		b.show(r, kb, say("service.none"))
		return
	}
	pages := (len(list) + pageSize - 1) / pageSize
	page = max(0, min(page, pages-1))
	now := b.now()
	kb := bottext.NewKeyboard("services")
	for _, v := range list[page*pageSize : min(len(list), (page+1)*pageSize)] {
		kb.Row(listed(fmt.Sprintf("%s · %s", v.ProductTitle, texts.DaysLeft(r.ctx, v.ExpiresAt, now)), fmt.Sprintf("m:v:%d", v.ID)))
	}
	var nav []bottext.Slot
	if page > 0 {
		nav = append(nav, b.btn(r.ctx, "list.prev", fmt.Sprintf("m:l:%d", page-1)))
	}
	if page < pages-1 {
		nav = append(nav, b.btn(r.ctx, "list.next", fmt.Sprintf("m:l:%d", page+1)))
	}
	kb.Row(nav...)
	kb.Row(b.btn(r.ctx, "nav.home", "h"))
	b.show(r, kb, say("service.list"))
}

func (b *Bot) owned(r req, id int64) (store.Service, bool) {
	v, err := b.sales.Own(r.ctx, r.user, id)
	if err != nil {
		b.gone(r)
		return store.Service{}, false
	}
	return v, true
}

func (b *Bot) serviceCard(r req, id int64) {
	v, ok := b.owned(r, id)
	if !ok {
		return
	}
	actions := b.sales.Actions(r.ctx, v)
	btn := func(action, key, data string) bottext.Slot {
		if !slices.Contains(actions, action) {
			return bottext.Slot{}
		}
		return b.btn(r.ctx, key, fmt.Sprintf(data, id))
	}
	kb := bottext.NewKeyboard("service")
	kb.Row(btn(sales.ActConnect, "svc.connect", "m:k:%d"), btn(sales.ActRenew, "svc.renew", "m:r:%d"))
	kb.Row(btn(sales.ActVolume, "svc.volume", "m:g:%d"), btn(sales.ActDays, "svc.days", "m:d:%d"))
	kb.Row(btn(sales.ActMove, "svc.move", "m:o:%d"))
	kb.Row(b.btn(r.ctx, "nav.back", "m:l:0"))
	parts, long := b.cardWithLink(r.ctx, v)
	if _, err := b.post(r.ctx, r.chat, r.msg, kb, "\n\n", parts...); err != nil {
		b.log.Info("send failed", "chat", r.chat, "err", err)
	}
	b.sendLinks(r.ctx, r.chat, long)
}

// card is the summary of one service.
func (b *Bot) card(ctx context.Context, v store.Service) part {
	return part{key: "service.card", v: botcopy.ServiceValues(ctx, v, b.now())}
}

// linkPart is the line of a subscription link, said with key. A link longer
// than a text may hold is returned to be sent on its own, so it is never cut.
func linkPart(key, link string) (part, []string) {
	if len(utf16.Encode([]rune(link))) > botcopy.LinkMax {
		return say("connect.link_next"), []string{link}
	}
	return say(key, "link", link), nil
}

// cardWithLink is the service summary with its subscription link when it has
// one by domain name, else how to get the configs.
func (b *Bot) cardWithLink(ctx context.Context, v store.Service) (parts []part, long []string) {
	parts = []part{b.card(ctx, v)}
	p, err := b.st.Panel(ctx, v.PanelID)
	if err != nil {
		b.log.Warn("service card: panel unreadable", "panel", v.PanelID, "err", err)
	}
	link := b.links.Address(ctx, v, p)
	if link == "" {
		// A service whose last delivery had nothing is promised nothing.
		if _, empty := b.noConfigs.Load(v.ID); empty {
			return parts, nil
		}
		return append(parts, say("connect.on_request")), nil
	}
	line, long := linkPart("connect.link", link)
	return append(parts, line), long
}

func (b *Bot) serviceLinks(r req, id int64) {
	out, err := b.sales.Links(r.ctx, r.user, id)
	switch {
	case errors.Is(err, sales.ErrNotYours):
		b.gone(r)
	case err != nil:
		b.oops(r, err)
	default:
		b.deliver(r.ctx, r.chat, out, "")
	}
}

// openOrder starts an order from a button and shows its payment screen.
func (b *Bot) openOrder(r req, start func() (store.Order, error), serviceID int64) {
	o, err := start()
	if err == nil {
		b.showOrder(r, o)
		return
	}
	back := b.backKb(r.ctx, "", fmt.Sprintf("m:v:%d", serviceID))
	switch {
	case isErr(err, sales.ErrNotYours):
		b.gone(r)
	case isErr(err, sales.ErrNotSold):
		b.show(r, back, say("service.not_sold"))
	case isErr(err, sales.ErrServiceEnded):
		b.show(r, back, say("service.ended"))
	case isErr(err, sales.ErrNoStock):
		b.show(r, back, say("service.no_capacity"))
	case isErr(err, sales.ErrAmount):
		b.show(r, back, say("service.bad_amount"))
	default:
		b.oops(r, err)
	}
}

// screenOfAmount is the declared screen of an amount question.
func screenOfAmount(code string) string {
	if code == "D" {
		return "days"
	}
	return "volume"
}

func (b *Bot) pickAmount(r req, id int64, code, title string, options []int, label func(int) string) {
	if _, ok := b.owned(r, id); !ok {
		return
	}
	kb := bottext.NewKeyboard(screenOfAmount(code))
	for _, n := range options {
		kb.Row(listed(label(n), fmt.Sprintf("m:%s:%d:%d", code, id, n)))
	}
	kb.Row(b.btn(r.ctx, "nav.back", fmt.Sprintf("m:v:%d", id)))
	b.show(r, kb, say(title))
}

func (b *Bot) pickLocation(r req, id int64) {
	v, ok := b.owned(r, id)
	if !ok {
		return
	}
	locs, err := b.sales.Locations(r.ctx)
	if err != nil {
		b.oops(r, err)
		return
	}
	kb := bottext.NewKeyboard("move")
	for _, l := range locs {
		if l.ID != v.LocationID {
			kb.Row(listed(l.Label, fmt.Sprintf("m:M:%d:%d", id, l.ID)))
		}
	}
	text := "service.ask_location"
	if kb.Empty() {
		// Another message, so not the arrangement of the question's screen.
		text, kb = "service.no_location", bottext.NewKeyboard("")
	}
	kb.Row(b.btn(r.ctx, "nav.back", fmt.Sprintf("m:v:%d", id)))
	b.show(r, kb, say(text))
}
