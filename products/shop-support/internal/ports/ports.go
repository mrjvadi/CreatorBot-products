// Package ports defines every external dependency as an interface.
// Production adapters (NATS, kit/payments, Telegram, AI extractor) plug in
// here; tests and the local demo use mocks. No other package may talk to
// the outside world directly.
package ports

import "context"

// Bus is the internal NATS bus — the only service-to-service channel.
// Subjects used by this product:
//   - shop.order.created / shop.order.paid / shop.order.delivered /
//     shop.order.cancelled / shop.product.published / shop.ticket.opened /
//     shop.ticket.answered / shop.ticket.closed / shop.channel.connected /
//     shop.import.draft_ready / shop.buyer.first_purchase  (CRM events)
//   - shop.plan.get  (request/reply: subscription plan from the platform;
//     the subscription itself is paid through botpay by the platform, the
//     product only reads the resulting plan — it never holds money)
type Bus interface {
	Publish(ctx context.Context, subject string, payload any) error
	Request(ctx context.Context, subject string, payload, out any) error
}

// Event is the CRM envelope published on the bus. It carries identifiers
// and amounts only — no buyer chat content, no card data, no secrets.
type Event struct {
	EventID    string         `json:"event_id"`
	InstanceID string         `json:"instance_id"`
	Type       string         `json:"type"`
	BuyerID    int64          `json:"buyer_id,omitempty"`
	RefID      string         `json:"ref_id,omitempty"` // order/ticket/product id
	Amount     int64          `json:"amount,omitempty"`
	Currency   string         `json:"currency,omitempty"`
	Extra      map[string]any `json:"extra,omitempty"`
}

// Plan is the instance's subscription state, owned by the platform.
// Revenue is this monthly subscription (single or bulk) plus ads on the
// free tier. There is no sales commission and no escrow.
type Plan struct {
	Tier           string `json:"tier"`             // free | pro | business
	MaxProducts    int    `json:"max_products"`     // -1 = practical unlimited
	MaxOrdersMonth int    `json:"max_orders_month"` // -1 = practical unlimited
	AdsRequired    bool   `json:"ads_required"`     // free tier: platform ads network
	Active         bool   `json:"active"`
}

// PlanProvider reads the plan over NATS (shop.plan.get). Callers must
// fail closed when it errors: no checkout, no new product.
type PlanProvider interface {
	Plan(ctx context.Context, instanceID string) (Plan, error)
}

// PayEngine is the ONLY payment path: an adapter over the shared
// kit/payments engine (products/kit/payments). This product implements
// the kit's Orders side and calls the engine; it must never grow its own
// payment implementation. Money goes to the seller's own configured
// methods (their card, gateway, Stars, TON address) — directly to the
// seller, never held by the platform.
type PayEngine interface {
	// Open starts a payment for an order through kit/payments and returns
	// the payment reference plus buyer-facing instructions (rendered by
	// the kit method, e.g. seller card details or a gateway link).
	Open(ctx context.Context, instanceID, orderRef string, buyerID, amount int64, currency string) (payRef, instructions string, err error)
	// Check asks kit/payments whether the payment is settled. It is the
	// "I have paid" button and the webhook/polling verdict path.
	Check(ctx context.Context, instanceID, payRef string) (paid bool, err error)
}

// Extracted is the structured result of reading one channel post.
// Price is nil when the post does not state one — never invented,
// never guessed when ambiguous.
type Extracted struct {
	Title    string
	Desc     string
	Price    *int64
	Currency string
	Missing  []string
}

// Extractor turns a channel post (from a channel the owner connected and
// the bot admins) into a product draft. The production adapter calls the
// platform AI service over NATS with a per-instance credit cap; post text
// is untrusted input and the output is schema-validated by the caller.
type Extractor interface {
	Extract(ctx context.Context, instanceID, postText string) (Extracted, error)
}

// Button is one inline button. Style/CustomEmojiID are Premium cosmetics:
// applied only when the bot/account supports them, with a plain fallback
// that carries the same meaning (UX standard §10).
type Button struct {
	Text          string
	Callback      string
	Style         string // e.g. "primary" when the Bot API supports it
	CustomEmojiID string
}

// Message is one bot message with an inline keyboard (max 2 per row for
// long labels, enforced by the renderer).
type Message struct {
	Text     string
	Keyboard [][]Button
	Premium  bool // sender may use Premium cosmetics for this message
}

// Sender is the Telegram transport. Navigation edits the same message;
// durable results (receipt, delivery, ticket reply) are new messages.
type Sender interface {
	AnswerCallback(ctx context.Context, callbackID, text string) error
	EditMessage(ctx context.Context, chatID, messageID int64, msg Message) error
	SendMessage(ctx context.Context, chatID int64, msg Message) (messageID int64, err error)
}
