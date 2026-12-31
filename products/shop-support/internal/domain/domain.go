// Package domain holds the shop-support data model. Every record carries
// InstanceID: one bot instance is one shop, and no query may cross instances.
package domain

import "time"

// Product statuses and delivery kinds.
const (
	StatusDraft     = "draft"
	StatusPublished = "published"
	StatusArchived  = "archived"

	DeliveryDigital = "digital" // delivered from one-time stock items
	DeliveryManual  = "manual"  // owner delivers, optionally with tracking code

	SourceManual  = "manual"
	SourceChannel = "channel_post"
)

// Order statuses. There is deliberately no escrow/held state: order money
// goes directly to the seller through kit/payments; the platform never
// holds it and takes no sales commission. Revenue is the bot subscription.
const (
	OrderPendingPayment = "pending_payment"
	OrderPaid           = "paid"
	OrderDelivering     = "delivering"
	OrderDelivered      = "delivered"
	OrderCancelled      = "cancelled"
)

// Ticket statuses.
const (
	TicketOpen     = "open"
	TicketAnswered = "answered"
	TicketClosed   = "closed"
)

// Category is a product grouping inside one instance.
type Category struct {
	ID         string
	InstanceID string
	TitleFA    string
	TitleEN    string
}

// Product is one sellable item. Price is in the minor unit of Currency
// (toman for IRT, nanoTON-style minor unit for TON, stars for XTR).
// Stock is -1 for unlimited.
type Product struct {
	ID              string
	InstanceID      string
	CategoryID      string
	TitleFA         string
	TitleEN         string
	DescFA          string
	DescEN          string
	Price           int64
	Currency        string
	Stock           int
	Delivery        string
	Status          string
	Source          string
	SourceChannelID int64
	SourcePostID    int64
	CreatedAt       time.Time
}

// Title returns the localized title, falling back to the other language.
func (p Product) Title(lang string) string {
	if lang == "en" && p.TitleEN != "" {
		return p.TitleEN
	}
	if p.TitleFA != "" {
		return p.TitleFA
	}
	return p.TitleEN
}

// StockItem is one one-time digital delivery payload (code/text). In
// production the payload is encrypted at rest (kit/secretbox); here it is
// opaque to the domain and only revealed after a confirmed payment.
type StockItem struct {
	ID         string
	InstanceID string
	ProductID  string
	Payload    string
	OrderID    string // empty while available
}

// CartItem is one line of a buyer's cart.
type CartItem struct {
	ProductID string
	Qty       int
}

// OrderItem snapshots title and price at purchase time; later product
// edits never rewrite an old order.
type OrderItem struct {
	ProductID string
	Title     string
	UnitPrice int64
	Qty       int
	Delivery  string
}

// Order is a confirmed purchase. PayRef is the kit/payments reference;
// the product stores amount/currency/reference only, never a balance.
type Order struct {
	ID              string
	InstanceID      string
	BuyerID         int64
	Items           []OrderItem
	Total           int64
	Currency        string
	Status          string
	PayRef          string
	PayInstructions string // kit payment instructions, kept so a pending order can be resumed
	PayMethod       string
	IdempotencyKey  string
	TrackingCode    string
	DeliveredItems  []string // digital payloads handed to the buyer
	CreatedAt       time.Time
	PaidAt          time.Time
}

// Buyer is the CRM record of one shop customer.
type Buyer struct {
	InstanceID      string
	TelegramID      int64
	Lang            string
	FirstSeen       time.Time
	LastSeen        time.Time
	OrdersCount     int
	TotalSpent      int64
	Tags            []string
	BroadcastOptIn  bool
	FirstPurchaseAt time.Time
}

// TicketMessage is one message in a support ticket.
type TicketMessage struct {
	From string // "buyer" or "owner"
	Text string
	At   time.Time
}

// Ticket is a support conversation, optionally linked to an order.
type Ticket struct {
	ID         string
	InstanceID string
	BuyerID    int64
	Subject    string
	OrderID    string
	Status     string
	Priority   string // normal | high
	CSAT       int    // 0 = not rated, 1..5
	Messages   []TicketMessage
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ChannelLink records a shop channel the owner connected. Import is only
// allowed when the bot is an admin of the channel AND the owner proved
// ownership; there is no scraping of other people's channels.
type ChannelLink struct {
	InstanceID     string
	ChannelID      int64
	BotIsAdmin     bool
	OwnerConfirmed bool
	LinkedAt       time.Time
}

// ImportDraft is a product draft extracted from one channel post. Missing
// lists fields the extractor could not find; price/stock are never
// invented. Nothing is published without the owner's explicit approval.
type ImportDraft struct {
	ID         string
	InstanceID string
	ChannelID  int64
	PostID     int64
	Title      string
	Desc       string
	Price      *int64 // nil = not found in the post
	Currency   string
	Missing    []string
	Status     string // pending | approved | rejected
	ProductID  string // set after approval
	CreatedAt  time.Time
}

// Settings are grouped the same way in the bot and the web panel
// (UX standard §11): appearance, shop, support, notifications.
type Settings struct {
	Appearance struct {
		WelcomeFA    string
		WelcomeEN    string
		PremiumEmoji bool // use custom emoji / button style when supported
	}
	Shop struct {
		Currency           string
		ManualDeliveryNote string
	}
	Support struct {
		CannedReplies []string
		AutoReplyFA   string
		AutoReplyEN   string
	}
	Notifications struct {
		OwnerChatID int64
	}
}

// DefaultSettings returns ready-to-use, professional defaults so the shop
// looks right from the first minute.
func DefaultSettings() Settings {
	var s Settings
	s.Appearance.WelcomeFA = "به فروشگاه ما خوش آمدید. از منوی زیر محصول‌ها را ببینید یا برای خرید و پشتیبانی در خدمتیم."
	s.Appearance.WelcomeEN = "Welcome to our shop. Browse the products below, or reach us for help with your order."
	s.Shop.Currency = "IRT"
	s.Support.AutoReplyFA = "پیام شما رسید. در اولین فرصت پاسخ می‌دهیم."
	s.Support.AutoReplyEN = "We received your message and will reply as soon as we can."
	return s
}
