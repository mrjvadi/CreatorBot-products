// Package bot is the Telegram UX layer, built to the platform UX standard:
//
//   - Navigation, pagination, back/home/cancel and wizard steps EDIT the
//     same message; receipts and delivery are NEW messages (§1).
//   - answerCallbackQuery fires immediately, before any heavy work (§3).
//   - Callback data carries only an action + short id — never a price or
//     plan; the server re-reads ownership, price and state (§2/§6).
//     Forged or stale callbacks get a calm stale-menu reply, never an
//     action.
//   - Confirmation page before payment; double-tap is idempotent (§3/§5).
//   - Premium button style / custom emoji only when enabled, with an
//     automatic plain fallback if the API rejects them (§10).
package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/i18n"
	"github.com/mrjvadi/products/digital-shop/internal/ports"
	"github.com/mrjvadi/products/digital-shop/internal/service"
)

// Update is the slice of a Telegram update this bot consumes.
type Update struct {
	ID         int64 // update_id, deduped
	InstanceID string
	ChatID     int64
	UserID     int64
	Username   string // sender's Telegram username, without @ ("" if none)
	Lang       i18n.Lang
	Text       string // message text ("" for callbacks)
	CallbackID string // "" for plain messages
	Callback   string // callback_data
	MessageID  int64  // message the callback belongs to
}

// session is the server-side wizard state; steps cannot be skipped by
// forged callbacks because the server owns the current step.
type session struct {
	step      string // "" | "recipient" | "confirm" | "paying"
	skuID     string
	recipient string
	quoteID   string
	orderID   string
	// confirmToken / payToken bind the money buttons to the exact
	// quote/order message that created them. A stale confirm button
	// from an old purchase carries an old token, matches nothing,
	// and can never push a different current purchase to payment.
	// The order id itself never travels in callback data.
	confirmToken string
	payToken     string
}

func newToken() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "" // fail closed: no token, button never validates
	}
	return hex.EncodeToString(b[:])
}

type Bot struct {
	svc        *service.Service
	tg         ports.Telegram
	premium    bool // bot/account premium: enables style + custom emoji
	tonToUSD   float64
	usdToToman float64

	mu       sync.Mutex
	sessions map[string]*session // instance/user
	seen     map[int64]bool      // update_id dedupe
}

func New(svc *service.Service, tg ports.Telegram, premium bool) *Bot {
	return &Bot{
		svc: svc, tg: tg, premium: premium,
		tonToUSD: 3.0, usdToToman: 90000, // placeholders, نیازمند تست واقعی
		sessions: map[string]*session{}, seen: map[int64]bool{},
	}
}

func (b *Bot) sess(u Update) *session {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := u.InstanceID + "/" + fmt.Sprint(u.UserID)
	s, ok := b.sessions[k]
	if !ok {
		s = &session{}
		b.sessions[k] = s
	}
	return s
}

// recipientPage asks who the purchase is for, with a one-tap
// "for myself" button so a beginner never has to find their own
// username. The username itself is read server-side from the
// update, never from callback data.
func (b *Bot) recipientPage(u Update) ports.Message {
	self := i18n.T(u.Lang, "for_myself")
	if u.Username != "" {
		self = i18n.T(u.Lang, "for_myself_named", "@"+u.Username)
	}
	return ports.Message{
		Text: i18n.T(u.Lang, "ask_recipient"),
		Buttons: [][]ports.Button{
			{{Text: self, CallbackData: "self"}},
			{{Text: i18n.T(u.Lang, "cancel"), CallbackData: "cancel"}},
		},
	}
}

// payingPage is the payment-instructions page. There is deliberately
// NO cancel button here: once payment may have happened, "cancel"
// would promise a refund that does not exist. The warning says so
// and the order stays trackable from My orders.
func (b *Bot) payingPage(u Update, s *session, instructions string) ports.Message {
	return ports.Message{
		Text: i18n.T(u.Lang, "pay_instructions", instructions) +
			"\n\n" + i18n.T(u.Lang, "pay_warning"),
		Buttons: [][]ports.Button{
			{b.primary(i18n.T(u.Lang, "paid_check"), "paid:"+s.payToken)},
			{{Text: i18n.T(u.Lang, "my_orders"), CallbackData: "orders"}},
		},
	}
}

// Handle processes one update. Callback answers go out first, always.
func (b *Bot) Handle(ctx context.Context, u Update) {
	b.mu.Lock()
	if b.seen[u.ID] {
		b.mu.Unlock()
		return // duplicate update: no double delivery, no double charge
	}
	b.seen[u.ID] = true
	b.mu.Unlock()

	if u.CallbackID != "" {
		_ = b.tg.AnswerCallback(ctx, u.CallbackID, "") // immediate, §3
		b.onCallback(ctx, u)
		return
	}
	b.onText(ctx, u)
}

func (b *Bot) onText(ctx context.Context, u Update) {
	s := b.sess(u)
	if strings.HasPrefix(u.Text, "/start") {
		if s.step != "paying" {
			s.step = ""
		} // a paying order is never silently dropped
		b.send(ctx, u, b.homePage(u))
		return
	}
	if s.step == "recipient" {
		recipient := strings.TrimSpace(u.Text)
		if err := domain.ValidateRecipient(recipient); err != nil {
			msg := b.recipientPage(u)
			msg.Text = i18n.T(u.Lang, "bad_recipient") + "\n\n" + msg.Text
			b.send(ctx, u, msg)
			return
		}
		s.recipient = recipient
		b.showConfirm(ctx, u, s, 0) // new message: wizard entered via text
		return
	}
	b.send(ctx, u, b.homePage(u))
}

// onCallback validates action + step + menu version before acting. Any
// mismatch is a forged/stale callback: calm reply, no action (§6/§8).
func (b *Bot) onCallback(ctx context.Context, u Update) {
	s := b.sess(u)
	parts := strings.Split(u.Callback, ":")
	action := parts[0]
	arg := ""
	if len(parts) > 1 {
		arg = parts[1]
	}
	switch action {
	case "home":
		if s.step != "paying" {
			s.step = ""
		}
		b.edit(ctx, u, b.homePage(u))
	case "cat":
		b.edit(ctx, u, b.categoryPage(u, domain.Category(arg), 0))
	case "page": // page:<cat>:<n>
		if len(parts) == 3 {
			n, _ := strconv.Atoi(parts[2])
			b.edit(ctx, u, b.categoryPage(u, domain.Category(parts[1]), n))
		}
	case "sku":
		if s.step == "paying" {
			// A stale catalogue button must not restart the wizard
			// and lose a possibly-paid order.
			b.edit(ctx, u, ports.Message{
				Text: i18n.T(u.Lang, "pay_warning"),
				Buttons: [][]ports.Button{
					{b.primary(i18n.T(u.Lang, "paid_check"), "paid:"+s.payToken)},
					{{Text: i18n.T(u.Lang, "my_orders"), CallbackData: "orders"}},
				},
			})
			return
		}
		sku, ok := domain.SKUByID(arg)
		if !ok {
			b.stale(ctx, u)
			return
		}
		s.skuID = arg
		s.confirmToken = ""
		if sku.Delivery == domain.DeliverToUsername {
			s.step = "recipient"
			b.edit(ctx, u, b.recipientPage(u))
			return
		}
		s.recipient = ""
		b.showConfirm(ctx, u, s, u.MessageID)
	case "self":
		if s.step != "recipient" || s.skuID == "" {
			b.stale(ctx, u)
			return
		}
		recipient := "@" + strings.TrimPrefix(u.Username, "@")
		if err := domain.ValidateRecipient(recipient); err != nil {
			msg := b.recipientPage(u)
			msg.Text = i18n.T(u.Lang, "no_username") + "\n\n" + msg.Text
			b.edit(ctx, u, msg)
			return
		}
		s.recipient = recipient
		b.showConfirm(ctx, u, s, u.MessageID)
	case "change_recipient":
		if s.step != "confirm" {
			b.stale(ctx, u)
			return
		}
		s.step = "recipient"
		s.quoteID, s.confirmToken = "", "" // old confirm button dies here
		b.edit(ctx, u, b.recipientPage(u))
	case "confirm":
		// Bound to this exact quote: a stale confirm button from an
		// older purchase (or a legacy token-less one) creates no
		// order and never confirms a different current purchase.
		b.mu.Lock()
		valid := s.step == "confirm" && s.quoteID != "" &&
			s.confirmToken != "" && arg == s.confirmToken
		if valid {
			s.confirmToken = "" // one-time: double tap cannot re-run
		}
		b.mu.Unlock()
		if !valid {
			b.stale(ctx, u)
			return
		}
		b.startPayment(ctx, u, s)
	case "paid":
		if s.step != "paying" || s.orderID == "" || s.payToken == "" || arg != s.payToken {
			b.stale(ctx, u)
			return
		}
		b.checkPaid(ctx, u, s)
	case "orders":
		b.edit(ctx, u, b.ordersPage(u))
	case "cancel":
		if s.step == "paying" {
			// A stale cancel button mid-payment must not pretend the
			// order/money is gone or drop the tracking path.
			b.edit(ctx, u, ports.Message{
				Text: i18n.T(u.Lang, "pay_warning"),
				Buttons: [][]ports.Button{
					{b.primary(i18n.T(u.Lang, "paid_check"), "paid:"+s.payToken)},
					{{Text: i18n.T(u.Lang, "my_orders"), CallbackData: "orders"}},
				},
			})
			return
		}
		s.step, s.skuID, s.quoteID, s.orderID = "", "", "", ""
		s.confirmToken, s.payToken = "", ""
		msg := b.homePage(u)
		msg.Text = i18n.T(u.Lang, "cancelled") + "\n\n" + msg.Text
		b.edit(ctx, u, msg)
	default:
		b.stale(ctx, u)
	}
}

func (b *Bot) stale(ctx context.Context, u Update) {
	msg := b.homePage(u)
	msg.Text = i18n.T(u.Lang, "stale_menu") + "\n\n" + msg.Text
	b.edit(ctx, u, msg)
}

// showConfirm issues the quote and renders the confirmation page (edit when
// we have a message to edit, new message after text input).
func (b *Bot) showConfirm(ctx context.Context, u Update, s *session, editID int64) {
	q, err := b.svc.Quote(u.InstanceID, u.UserID, s.skuID, s.recipient)
	if err != nil {
		b.editOrSend(ctx, u, editID, b.errorPage(u, err))
		return
	}
	s.quoteID = q.ID
	s.step = "confirm"
	s.confirmToken = newToken()
	sku, _ := domain.SKUByID(s.skuID)
	title := sku.TitleFA
	if u.Lang == i18n.EN {
		title = sku.TitleEN
	}
	amount := i18n.DisplayAmount(u.Lang, q.Price.Minor, b.tonToUSD, b.usdToToman)
	var body string
	if sku.Delivery == domain.DeliverToUsername {
		body = i18n.T(u.Lang, "confirm_body", title, s.recipient, amount)
	} else {
		body = i18n.T(u.Lang, "confirm_body_code", title, amount)
	}
	buttons := [][]ports.Button{
		{b.primary(i18n.T(u.Lang, "confirm_amount", amount), "confirm:"+s.confirmToken)},
	}
	if sku.Delivery == domain.DeliverToUsername {
		buttons = append(buttons, []ports.Button{
			{Text: i18n.T(u.Lang, "change_recipient"), CallbackData: "change_recipient"}})
	}
	buttons = append(buttons, []ports.Button{
		{Text: i18n.T(u.Lang, "cancel"), CallbackData: "cancel"}})
	msg := ports.Message{
		Text:    i18n.T(u.Lang, "confirm_title") + "\n\n" + body,
		Buttons: buttons,
	}
	b.editOrSend(ctx, u, editID, msg)
}

func (b *Bot) startPayment(ctx context.Context, u Update, s *session) {
	// Idempotency key is stable for this wizard run: double-tap reuses it.
	order, err := b.svc.CreateOrder(u.InstanceID, u.UserID, s.quoteID,
		fmt.Sprintf("buy:%d:%s", u.UserID, s.quoteID))
	if err != nil {
		b.edit(ctx, u, b.errorPage(u, err))
		return
	}
	s.orderID = order.ID
	s.step = "paying"
	s.payToken = newToken()
	sess, err := b.svc.OpenPayment(ctx, u.InstanceID, order.ID, u.UserID, "ton")
	if err != nil {
		b.edit(ctx, u, b.errorPage(u, err))
		return
	}
	b.edit(ctx, u, b.payingPage(u, s, sess.Instructions))
}

func (b *Bot) checkPaid(ctx context.Context, u Update, s *session) {
	order, err := b.svc.ConfirmPaymentAndDeliver(ctx, u.InstanceID, s.orderID, u.UserID)
	if err != nil {
		b.edit(ctx, u, b.errorPage(u, err))
		return
	}
	switch order.State {
	case domain.StateDelivered:
		// Receipt + delivery: NEW messages that stay in history (§1ب).
		// The menu message is neutralised so it cannot be tapped again.
		b.edit(ctx, u, ports.Message{Text: i18n.T(u.Lang, "delivering")})
		sku, _ := domain.SKUByID(order.SKUID)
		title := sku.TitleFA
		if u.Lang == i18n.EN {
			title = sku.TitleEN
		}
		b.send(ctx, u, ports.Message{Text: i18n.T(u.Lang, "receipt_title") + "\n\n" +
			i18n.T(u.Lang, "receipt_body", order.ID, title,
				i18n.DisplayAmount(u.Lang, order.Price.Minor, b.tonToUSD, b.usdToToman)),
			Buttons: [][]ports.Button{{{Text: i18n.T(u.Lang, "my_orders"), CallbackData: "orders"},
				{Text: i18n.T(u.Lang, "home"), CallbackData: "home"}}}})
		if order.DeliverySecret != "" {
			if sku.Delivery == domain.DeliverNumber {
				b.send(ctx, u, ports.Message{Text: i18n.T(u.Lang, "delivery_number", order.DeliveryNote, order.DeliverySecret)})
			} else {
				b.send(ctx, u, ports.Message{Text: i18n.T(u.Lang, "delivery_code", order.DeliverySecret)})
			}
		}
		s.step, s.payToken = "", ""
	case domain.StateFailedRefunded:
		b.send(ctx, u, ports.Message{Text: i18n.T(u.Lang, "failed_refunded", order.ID), Buttons: [][]ports.Button{{{Text: i18n.T(u.Lang, "home"), CallbackData: "home"}}}})
		s.step, s.payToken = "", ""
	case domain.StateUncertain, domain.StateManualReview:
		b.send(ctx, u, ports.Message{Text: i18n.T(u.Lang, "uncertain", order.ID), Buttons: [][]ports.Button{{{Text: i18n.T(u.Lang, "my_orders"), CallbackData: "orders"}, {Text: i18n.T(u.Lang, "home"), CallbackData: "home"}}}})
		s.step, s.payToken = "", ""
	default: // payment not confirmed yet: edit same message, retry button
		b.edit(ctx, u, ports.Message{
			Text: i18n.T(u.Lang, "pay_pending"),
			Buttons: [][]ports.Button{
				{b.primary(i18n.T(u.Lang, "retry"), "paid:"+s.payToken)},
				{{Text: i18n.T(u.Lang, "home"), CallbackData: "home"}},
			},
		})
	}
}

// ---- pages ----

func (b *Bot) homePage(u Update) ports.Message {
	return ports.Message{
		Text: i18n.T(u.Lang, "shop_title") + "\n\n" + i18n.T(u.Lang, "choose_category"),
		Buttons: [][]ports.Button{
			{{Text: i18n.T(u.Lang, "cat_stars"), CallbackData: "cat:stars"},
				{Text: i18n.T(u.Lang, "cat_premium"), CallbackData: "cat:premium"}},
			{{Text: i18n.T(u.Lang, "cat_number"), CallbackData: "cat:number"},
				{Text: i18n.T(u.Lang, "cat_gift"), CallbackData: "cat:gift"}},
			{{Text: i18n.T(u.Lang, "my_orders"), CallbackData: "orders"}},
		},
	}
}

const pageSize = 8

func (b *Bot) categoryPage(u Update, cat domain.Category, page int) ports.Message {
	items := b.svc.Catalog(u.InstanceID, cat)
	if len(items) == 0 {
		return ports.Message{
			Text:    i18n.T(u.Lang, "empty_category"),
			Buttons: [][]ports.Button{{{Text: i18n.T(u.Lang, "back"), CallbackData: "home"}}},
		}
	}
	if page < 0 {
		page = 0
	}
	start := page * pageSize
	if start >= len(items) {
		start = 0
		page = 0
	}
	end := start + pageSize
	if end > len(items) {
		end = len(items)
	}
	var rows [][]ports.Button
	for _, it := range items[start:end] {
		title := it.SKU.TitleFA
		if u.Lang == i18n.EN {
			title = it.SKU.TitleEN
		}
		label := title + " — " + i18n.DisplayAmount(u.Lang, it.Listing.Price.Minor, b.tonToUSD, b.usdToToman)
		rows = append(rows, []ports.Button{{Text: label, CallbackData: "sku:" + it.SKU.ID}})
	}
	var nav []ports.Button
	if page > 0 {
		nav = append(nav, ports.Button{Text: i18n.T(u.Lang, "prev"), CallbackData: fmt.Sprintf("page:%s:%d", cat, page-1)})
	}
	if end < len(items) {
		nav = append(nav, ports.Button{Text: i18n.T(u.Lang, "next"), CallbackData: fmt.Sprintf("page:%s:%d", cat, page+1)})
	}
	if len(nav) > 0 {
		rows = append(rows, nav)
	}
	rows = append(rows, []ports.Button{{Text: i18n.T(u.Lang, "back"), CallbackData: "home"}})
	return ports.Message{Text: i18n.T(u.Lang, "cat_"+string(cat)), Buttons: rows}
}

func (b *Bot) ordersPage(u Update) ports.Message {
	orders := b.svc.BuyerOrders(u.InstanceID, u.UserID)
	s := b.sess(u)
	var extra [][]ports.Button
	if s.step == "paying" && s.payToken != "" {
		extra = append(extra, []ports.Button{
			b.primary(i18n.T(u.Lang, "check_current_order"), "paid:"+s.payToken)})
	}
	if len(orders) == 0 {
		return ports.Message{
			Text:    i18n.T(u.Lang, "empty_orders"),
			Buttons: append(extra, []ports.Button{{Text: i18n.T(u.Lang, "home"), CallbackData: "home"}}),
		}
	}
	var lines []string
	for i, o := range orders {
		if i >= pageSize {
			break
		}
		sku, _ := domain.SKUByID(o.SKUID)
		title := sku.TitleFA
		if u.Lang == i18n.EN {
			title = sku.TitleEN
		}
		lines = append(lines, i18n.T(u.Lang, "order_line", o.ID, title, stateLabel(u.Lang, o.State)))
	}
	return ports.Message{
		Text: i18n.T(u.Lang, "my_orders") + "\n\n" + strings.Join(lines, "\n"),
		Buttons: append(extra, []ports.Button{
			{Text: i18n.T(u.Lang, "back"), CallbackData: "home"}}),
	}
}

func stateLabel(lang i18n.Lang, st domain.OrderState) string {
	switch st {
	case domain.StateDelivered, domain.StateFailedRefunded, domain.StateUncertain,
		domain.StatePaid, domain.StateAwaitingPayment:
		return i18n.T(lang, "state_"+string(st))
	default:
		return i18n.T(lang, "state_other")
	}
}

func (b *Bot) errorPage(u Update, err error) ports.Message {
	key := "generic_error"
	switch {
	case err == domain.ErrQuoteExpired:
		key = "quote_expired"
	case err == domain.ErrCapExceeded:
		key = "cap_exceeded"
	case err == domain.ErrRecipient:
		key = "bad_recipient"
	}
	return ports.Message{
		Text: i18n.T(u.Lang, key),
		Buttons: [][]ports.Button{
			{{Text: i18n.T(u.Lang, "home"), CallbackData: "home"}},
		},
	}
}

// ---- sending with premium fallback (§10) ----

// primary marks the main action; style/custom emoji only when premium.
func (b *Bot) primary(text, data string) ports.Button {
	btn := ports.Button{Text: text, CallbackData: data}
	if b.premium {
		btn.Style = "primary"
	}
	return btn
}

func plain(msg ports.Message) ports.Message {
	out := ports.Message{Text: msg.Text}
	for _, row := range msg.Buttons {
		var r []ports.Button
		for _, btn := range row {
			btn.Style, btn.CustomEmojiID = "", ""
			r = append(r, btn)
		}
		out.Buttons = append(out.Buttons, r)
	}
	return out
}

func (b *Bot) send(ctx context.Context, u Update, msg ports.Message) {
	if _, err := b.tg.Send(ctx, u.ChatID, msg); err != nil {
		_, _ = b.tg.Send(ctx, u.ChatID, plain(msg)) // safe fallback, same meaning
	}
}

func (b *Bot) edit(ctx context.Context, u Update, msg ports.Message) {
	if u.MessageID == 0 {
		b.send(ctx, u, msg)
		return
	}
	if err := b.tg.Edit(ctx, u.ChatID, u.MessageID, msg); err != nil {
		if err2 := b.tg.Edit(ctx, u.ChatID, u.MessageID, plain(msg)); err2 != nil {
			// Message not editable (old/deleted): new message, §1ج.
			b.send(ctx, u, plain(msg))
		}
	}
}

func (b *Bot) editOrSend(ctx context.Context, u Update, editID int64, msg ports.Message) {
	if editID != 0 {
		u.MessageID = editID
		b.edit(ctx, u, msg)
		return
	}
	b.send(ctx, u, msg)
}
