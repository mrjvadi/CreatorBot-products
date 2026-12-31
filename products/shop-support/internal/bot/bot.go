// Package bot is the Telegram buyer interface.
//
// UX contract (telegram-bot-ux-standard-fa.md):
//   - navigation, pagination, wizard steps, errors: EDIT the same message
//   - durable results (order receipt, digital delivery, ticket reply):
//     NEW message, and the old menu is neutralized
//   - every callback is answered immediately, before any heavy work
//   - double taps are harmless: order confirmation is idempotent and the
//     confirm nonce is single-use
//   - callback data carries only action+id; price/ownership are re-read
//     from the store; forged/stale callbacks get a safe "outdated menu"
//   - Premium cosmetics (custom emoji / button style) only when enabled
//     in settings, always with a plain fallback of identical meaning
package bot

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/i18n"
	"github.com/mrjvadi/products/shop-support/internal/ports"
	"github.com/mrjvadi/products/shop-support/internal/security"
	"github.com/mrjvadi/products/shop-support/internal/service"
)

const pageSize = 8

// Update is the transport-agnostic slice of a Telegram update the bot
// needs. The production adapter maps Bot API updates onto it.
type Update struct {
	UpdateID   int64
	InstanceID string
	ChatID     int64
	UserID     int64
	LangCode   string
	Text       string // message text (commands / ticket body)
	CallbackID string // non-empty for callback queries
	Callback   string // callback_data
	MessageID  int64  // message the callback belongs to
}

type session struct {
	lang         i18n.Lang
	awaitTicket  bool
	awaitSearch  bool
	confirmNonce string
	nonceExpiry  time.Time
	confirmTotal int64
	confirmCurr  string
	updatedAt    time.Time
}

// Bot handles updates for any number of instances (shops).
type Bot struct {
	Svc    *service.Service
	Sender ports.Sender
	Limit  *security.RateLimiter
	Now    func() time.Time

	mu       sync.Mutex
	sessions map[string]*session
	seen     map[string]bool // instance|updateID dedupe
}

// New builds a Bot with a per-user rate limit (burst 10, refill 2/s).
func New(svc *service.Service, sender ports.Sender) *Bot {
	return &Bot{
		Svc: svc, Sender: sender, Limit: security.NewRateLimiter(2, 10),
		Now: time.Now, sessions: map[string]*session{}, seen: map[string]bool{},
	}
}

func (b *Bot) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}

func (b *Bot) sessionFor(u Update) *session {
	b.mu.Lock()
	defer b.mu.Unlock()
	k := fmt.Sprintf("%s\x00%d", u.InstanceID, u.UserID)
	s, ok := b.sessions[k]
	if !ok || b.now().Sub(s.updatedAt) > 24*time.Hour {
		s = &session{lang: i18n.Normalize(u.LangCode)}
		b.sessions[k] = s
	}
	s.updatedAt = b.now()
	return s
}

// dedupe reports whether this update was already processed.
func (b *Bot) dedupe(u Update) bool {
	if u.UpdateID == 0 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	k := fmt.Sprintf("%s\x00%d", u.InstanceID, u.UpdateID)
	if b.seen[k] {
		return true
	}
	if len(b.seen) > 100000 { // bounded memory; oldest window dropped
		b.seen = map[string]bool{}
	}
	b.seen[k] = true
	return false
}

// Handle processes one update. It never panics on forged input.
func (b *Bot) Handle(ctx context.Context, u Update) {
	if u.InstanceID == "" || u.UserID == 0 || b.dedupe(u) {
		return
	}
	sess := b.sessionFor(u)
	b.Svc.TouchBuyer(u.InstanceID, u.UserID, string(sess.lang))
	if u.CallbackID != "" {
		// Answer immediately, before any work (UX §3).
		_ = b.Sender.AnswerCallback(ctx, u.CallbackID, "")
		if !b.Limit.Allow(fmt.Sprintf("%s:%d", u.InstanceID, u.UserID)) {
			b.edit(ctx, u, b.simple(sess.lang, "err.rate", homeBtn(sess.lang)))
			return
		}
		b.handleCallback(ctx, u, sess)
		return
	}
	if !b.Limit.Allow(fmt.Sprintf("%s:%d", u.InstanceID, u.UserID)) {
		return
	}
	b.handleMessage(ctx, u, sess)
}

func (b *Bot) handleMessage(ctx context.Context, u Update, sess *session) {
	text := strings.TrimSpace(u.Text)
	if sess.awaitSearch && text != "" && !strings.HasPrefix(text, "/") {
		sess.awaitSearch = false
		_, _ = b.Sender.SendMessage(ctx, u.ChatID, b.searchView(u, sess, text))
		return
	}
	if sess.awaitTicket && text != "" && !strings.HasPrefix(text, "/") {
		sess.awaitTicket = false
		subject, body := service.SplitSubject(text)
		t, err := b.Svc.OpenTicket(ctx, u.InstanceID, u.UserID, subject, body, "")
		if err != nil {
			_, _ = b.Sender.SendMessage(ctx, u.ChatID, b.simple(sess.lang, "err.generic", homeBtn(sess.lang)))
			return
		}
		// Ticket confirmation is a durable result: new message.
		_, _ = b.Sender.SendMessage(ctx, u.ChatID, ports.Message{
			Text:     i18n.T(sess.lang, "ticket.created", t.ID),
			Keyboard: [][]ports.Button{{homeBtn(sess.lang)}},
		})
		return
	}
	// /start (incl. deep link buy_<productID> from a channel post button)
	if strings.HasPrefix(text, "/start") {
		if arg := strings.TrimSpace(strings.TrimPrefix(text, "/start")); strings.HasPrefix(arg, "buy_") {
			if id := strings.TrimPrefix(arg, "buy_"); security.ValidID(id) {
				if msg, ok := b.productView(u, sess, id); ok {
					_, _ = b.Sender.SendMessage(ctx, u.ChatID, msg)
					return
				}
			}
		}
		_, _ = b.Sender.SendMessage(ctx, u.ChatID, b.homeView(u, sess))
		return
	}
	_, _ = b.Sender.SendMessage(ctx, u.ChatID, b.homeView(u, sess))
}

// parseCallback validates callback_data shape: v1:<action>[:<arg>...],
// total <= 64 bytes (Telegram limit), ids pass ValidID.
func parseCallback(data string) (action string, args []string, ok bool) {
	if len(data) > 64 {
		return "", nil, false
	}
	parts := strings.Split(data, ":")
	if len(parts) < 2 || parts[0] != "v1" {
		return "", nil, false
	}
	for _, a := range parts[2:] {
		if !security.ValidID(a) {
			return "", nil, false
		}
	}
	return parts[1], parts[2:], true
}

func cb(action string, args ...string) string {
	return "v1:" + action + strings.Join(append([]string{""}, args...), ":")
}

func (b *Bot) handleCallback(ctx context.Context, u Update, sess *session) {
	action, args, ok := parseCallback(u.Callback)
	if !ok {
		b.edit(ctx, u, b.simple(sess.lang, "err.stale", homeBtn(sess.lang)))
		return
	}
	lang := sess.lang
	switch action {
	case "home":
		sess.awaitTicket = false
		b.edit(ctx, u, b.homeView(u, sess))
	case "lang":
		if sess.lang == i18n.FA {
			sess.lang = i18n.EN
		} else {
			sess.lang = i18n.FA
		}
		b.edit(ctx, u, b.homeView(u, sess))
	case "search":
		sess.awaitSearch = true
		b.edit(ctx, u, ports.Message{Text: i18n.T(sess.lang, "search.ask"),
			Keyboard: [][]ports.Button{{homeBtn(sess.lang)}}})
	case "cats":
		b.edit(ctx, u, b.categoriesView(u, sess))
	case "cat": // cat:<categoryID>:<page>
		if len(args) != 2 {
			b.stale(ctx, u, sess)
			return
		}
		page, _ := strconv.Atoi(args[1])
		b.edit(ctx, u, b.productsView(u, sess, args[0], page))
	case "prod": // prod:<productID>
		if len(args) != 1 {
			b.stale(ctx, u, sess)
			return
		}
		if msg, found := b.productView(u, sess, args[0]); found {
			b.edit(ctx, u, msg)
		} else {
			b.stale(ctx, u, sess)
		}
	case "add": // add:<productID>
		if len(args) != 1 {
			b.stale(ctx, u, sess)
			return
		}
		err := b.Svc.AddToCart(u.InstanceID, u.UserID, args[0])
		if errors.Is(err, service.ErrOutOfStock) {
			b.edit(ctx, u, b.simple(lang, "err.out_stock", backBtn(lang, "cats"), homeBtn(lang)))
			return
		}
		if err != nil {
			b.stale(ctx, u, sess)
			return
		}
		b.edit(ctx, u, b.cartView(u, sess))
	case "cart":
		b.edit(ctx, u, b.cartView(u, sess))
	case "inc", "dec", "del": // cart line quantity / remove
		if len(args) != 1 {
			b.stale(ctx, u, sess)
			return
		}
		qty := 0
		lines, _, _ := b.Svc.Cart(u.InstanceID, u.UserID)
		for _, l := range lines {
			if l.Product.ID == args[0] {
				qty = l.Qty
			}
		}
		switch action {
		case "inc":
			qty++
		case "dec":
			qty--
		case "del":
			qty = 0
		}
		if qty < 0 {
			qty = 0
		}
		if err := b.Svc.SetCartQty(u.InstanceID, u.UserID, args[0], qty); err != nil {
			if errors.Is(err, service.ErrOutOfStock) {
				b.edit(ctx, u, b.simple(lang, "err.out_stock", backBtn(lang, "cart"), homeBtn(lang)))
				return
			}
			b.stale(ctx, u, sess)
			return
		}
		b.edit(ctx, u, b.cartView(u, sess))
	case "clearcart":
		b.Svc.ClearCart(u.InstanceID, u.UserID)
		b.edit(ctx, u, b.cartView(u, sess))
	case "resume": // resume:<orderID> — finish paying a pending order
		if len(args) != 1 {
			b.stale(ctx, u, sess)
			return
		}
		b.resumePayment(ctx, u, sess, args[0])
	case "checkout":
		b.edit(ctx, u, b.checkoutView(u, sess))
	case "confirm": // confirm:<nonce> — summary was shown, nonce single-use
		if len(args) != 1 || sess.confirmNonce == "" || args[0] != sess.confirmNonce || b.now().After(sess.nonceExpiry) {
			b.stale(ctx, u, sess)
			return
		}
		nonce := sess.confirmNonce
		sess.confirmNonce = "" // consume before work: double tap is a no-op
		if _, total, currency := b.Svc.Cart(u.InstanceID, u.UserID); total != sess.confirmTotal || currency != sess.confirmCurr {
			// Price moved since summary: show fresh summary, no order yet.
			msg := b.checkoutView(u, sess)
			msg.Text = i18n.T(lang, "checkout.price_changed") + "\n\n" + msg.Text
			b.edit(ctx, u, msg)
			return
		}
		b.confirmOrder(ctx, u, sess, nonce)
	case "paid": // paid:<orderID> — "I have paid"
		if len(args) != 1 {
			b.stale(ctx, u, sess)
			return
		}
		b.checkPaid(ctx, u, sess, args[0])
	case "orders":
		b.edit(ctx, u, b.ordersView(u, sess))
	case "support":
		b.edit(ctx, u, b.supportView(u, sess))
	case "ticket_new":
		sess.awaitTicket = true
		b.edit(ctx, u, b.simple(lang, "support.ask", backBtn(lang, "support"), homeBtn(lang)))
	default:
		b.stale(ctx, u, sess)
	}
}

func (b *Bot) confirmOrder(ctx context.Context, u Update, sess *session, nonce string) {
	lang := sess.lang
	order, instructions, err := b.Svc.ConfirmOrder(ctx, u.InstanceID, u.UserID, nonce)
	if errors.Is(err, service.ErrPlanUnknown) || errors.Is(err, service.ErrPlanLimit) {
		b.edit(ctx, u, b.simple(lang, "err.plan", homeBtn(lang)))
		return
	}
	if errors.Is(err, service.ErrOutOfStock) {
		b.edit(ctx, u, b.simple(lang, "err.out_stock", backBtn(lang, "cart"), homeBtn(lang)))
		return
	}
	if err != nil {
		b.edit(ctx, u, b.simple(lang, "err.generic", backBtn(lang, "cart"), homeBtn(lang)))
		return
	}
	// Payment instructions edit the summary message; the receipt after
	// payment is a new durable message.
	text := i18n.T(lang, "pay.title", order.ID) + "\n" +
		i18n.T(lang, "cart.total", i18n.Money(lang, order.Total, order.Currency))
	if instructions != "" {
		text += "\n\n" + instructions
	}
	b.edit(ctx, u, ports.Message{
		Text: text,
		Keyboard: [][]ports.Button{
			{{Text: i18n.T(lang, "btn.paid_check"), Callback: cb("paid", order.ID), Style: "primary"}},
			{backBtn(lang, "orders"), homeBtn(lang)},
		},
	})
}

// resumePayment reopens the payment step for a pending order from
// "My orders" — leaving the payment page never loses the order.
func (b *Bot) resumePayment(ctx context.Context, u Update, sess *session, orderID string) {
	lang := sess.lang
	order, instructions, err := b.Svc.ResumePayment(ctx, u.InstanceID, orderID, u.UserID)
	if err != nil {
		b.edit(ctx, u, b.simple(lang, "err.generic", backBtn(lang, "orders"), homeBtn(lang)))
		return
	}
	text := i18n.T(lang, "pay.resume", order.ID, i18n.Money(lang, order.Total, order.Currency))
	if instructions != "" {
		text += "\n\n" + instructions
	}
	b.edit(ctx, u, ports.Message{
		Text: text,
		Keyboard: [][]ports.Button{
			{{Text: i18n.T(lang, "btn.paid_check"), Callback: cb("paid", order.ID), Style: "primary"}},
			{backBtn(lang, "orders"), homeBtn(lang)},
		},
	})
}

func (b *Bot) checkPaid(ctx context.Context, u Update, sess *session, orderID string) {
	lang := sess.lang
	order, paid, err := b.Svc.CheckPayment(ctx, u.InstanceID, orderID, u.UserID)
	if err != nil {
		b.edit(ctx, u, b.simple(lang, "err.generic", backBtn(lang, "orders"), homeBtn(lang)))
		return
	}
	if !paid {
		b.edit(ctx, u, ports.Message{
			Text: i18n.T(lang, "pay.waiting"),
			Keyboard: [][]ports.Button{
				{{Text: i18n.T(lang, "btn.paid_check"), Callback: cb("paid", order.ID), Style: "primary"}},
				{backBtn(lang, "orders"), homeBtn(lang)},
			},
		})
		return
	}
	// Receipt + delivery: NEW durable messages. Old menu neutralized.
	b.edit(ctx, u, b.homeView(u, sess))
	_, _ = b.Sender.SendMessage(ctx, u.ChatID, ports.Message{
		Text: i18n.T(lang, "order.receipt", order.ID, i18n.Money(lang, order.Total, order.Currency)),
	})
	if len(order.DeliveredItems) > 0 {
		_, _ = b.Sender.SendMessage(ctx, u.ChatID, ports.Message{
			Text: i18n.T(lang, "order.delivery", order.ID, strings.Join(order.DeliveredItems, "\n")),
		})
	} else if order.Status == domain.OrderDelivering {
		_, _ = b.Sender.SendMessage(ctx, u.ChatID, ports.Message{Text: i18n.T(lang, "order.manual")})
	}
}

// NotifyTicketReply delivers an owner reply as a new message (durable).
func (b *Bot) NotifyTicketReply(ctx context.Context, instance string, buyerID int64, ticketID, text string) {
	lang := i18n.FA
	if buyer, ok := b.Svc.Store.Buyer(instance, buyerID); ok {
		lang = i18n.Normalize(buyer.Lang)
	}
	_, _ = b.Sender.SendMessage(ctx, buyerID, ports.Message{
		Text: i18n.T(lang, "ticket.reply", ticketID, text),
	})
}

// NotifyDelivered tells the buyer a manual order was delivered (new msg).
func (b *Bot) NotifyDelivered(ctx context.Context, instance string, order domain.Order) {
	lang := i18n.FA
	if buyer, ok := b.Svc.Store.Buyer(instance, order.BuyerID); ok {
		lang = i18n.Normalize(buyer.Lang)
	}
	text := i18n.T(lang, "order.receipt", order.ID, i18n.Money(lang, order.Total, order.Currency))
	if order.TrackingCode != "" {
		text += "\n" + order.TrackingCode
	}
	_, _ = b.Sender.SendMessage(ctx, order.BuyerID, ports.Message{Text: text})
}

func (b *Bot) stale(ctx context.Context, u Update, sess *session) {
	b.edit(ctx, u, b.simple(sess.lang, "err.stale", homeBtn(sess.lang)))
}

// edit applies Premium cosmetics when enabled, and falls back to a new
// message when the old one cannot be edited (UX §1ج). "not modified"
// style errors never reach the user.
func (b *Bot) edit(ctx context.Context, u Update, msg ports.Message) {
	msg = b.decorate(u.InstanceID, msg)
	if u.MessageID != 0 {
		if err := b.Sender.EditMessage(ctx, u.ChatID, u.MessageID, msg); err == nil {
			return
		}
		// Retry once plain (Premium may be unsupported), then new message.
		plain := stripPremium(msg)
		if err := b.Sender.EditMessage(ctx, u.ChatID, u.MessageID, plain); err == nil {
			return
		}
		_, _ = b.Sender.SendMessage(ctx, u.ChatID, plain)
		return
	}
	_, _ = b.Sender.SendMessage(ctx, u.ChatID, msg)
}

// decorate enables Premium cosmetics only when the owner turned them on.
func (b *Bot) decorate(instance string, msg ports.Message) ports.Message {
	if b.Svc.Settings(instance).Appearance.PremiumEmoji {
		msg.Premium = true
	}
	return msg
}

func stripPremium(msg ports.Message) ports.Message {
	msg.Premium = false
	for i := range msg.Keyboard {
		for j := range msg.Keyboard[i] {
			msg.Keyboard[i][j].Style = ""
			msg.Keyboard[i][j].CustomEmojiID = ""
		}
	}
	return msg
}

func newNonce() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("n%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf[:])
}
