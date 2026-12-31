// Package ports defines every external boundary as an interface. Real
// adapters (NATS, botpay, kit/payments, Telegram Bot API) are wired by the
// platform at deploy time; tests and the local demo use fakes. This product
// never implements payments, balances or transport itself.
package ports

import (
	"context"
	"errors"
	"time"
)

// ErrPremiumUnsupported: Telegram rejected premium styling; caller retries plain.
var ErrPremiumUnsupported = errors.New("ports: premium styling unsupported")

// Bus is internal NATS. Publish = JetStream event; Request = request/reply.
type Bus interface {
	Publish(ctx context.Context, subject string, payload []byte) error
	Request(ctx context.Context, subject string, payload []byte) ([]byte, error)
}

// Botpay is the platform money service. It is only ASKED here (is this
// instance's bot rental active?); this product never writes a balance and
// never holds the owner's subscription money.
type Botpay interface {
	// EntitlementOK reports whether the instance may sell right now
	// (rental paid, or free tier). Any error must fail closed.
	EntitlementOK(ctx context.Context, instanceID string) (bool, error)
}

// CheckoutRequest is what we hand to the shared kit/payments engine.
// The engine owns methods (owner's card/gateway/wallet/Stars/TON),
// receipts, review and settlement; money lands with the owner directly.
type CheckoutRequest struct {
	InstanceID  string
	OrderRef    string // our order id, the kit "order" string
	BuyerID     int64
	AmountMinor int64
	Currency    string
	Title       string
	Idempotency string
	ExpiresAt   time.Time
}

// KitPayments mirrors the kit/payments engine surface this product calls
// (Choices/Open/PayFromWallet/Refund in kit terms). The product implements
// the kit Orders side by reporting Payable/Settle through its own service
// methods (ConfirmKitPaid); it contains no payment implementation.
type KitPayments interface {
	// OpenCheckout opens a payment for an order and returns the kit
	// checkout reference the buyer pays through.
	OpenCheckout(ctx context.Context, req CheckoutRequest) (checkoutRef string, err error)
	// Refund asks kit/payments to return a payment (late/duplicate payment,
	// or owner-approved refund). The kit moves the money, not us.
	Refund(ctx context.Context, instanceID, orderRef, paymentRef, reason string) error
}

// CheckoutUI is the optional kit/payments surface that turns a checkout
// reference into the buyer-facing payment page. The production kit adapter
// MUST implement it (or return an https CheckoutRef from OpenCheckout);
// without it the bot shows an explicit saved-order page with a payment
// check button instead of a dead end.
type CheckoutUI interface {
	CheckoutURL(ctx context.Context, instanceID, checkoutRef string) (string, error)
	CheckPaid(ctx context.Context, instanceID, checkoutRef string) (paid bool, err error)
}

// Button is one inline button. Style/CustomEmojiID are premium-only and
// always optional: meaning must survive without them (UX standard §10).
type Button struct {
	Text          string
	CallbackData  string
	URL           string
	Style         string // e.g. "primary"; "" = default
	CustomEmojiID string
}

// Message is a bot message to send or edit.
type Message struct {
	ChatID  int64
	Text    string
	Buttons [][]Button
}

// Telegram is the Bot API surface used. Edit vs Send is decided by the bot
// layer per the UX standard; this port just executes.
type Telegram interface {
	AnswerCallback(ctx context.Context, callbackID, text string) error
	Send(ctx context.Context, m Message) (messageID int64, err error)
	Edit(ctx context.Context, messageID int64, m Message) error
	// CreateInviteLink: member_limit=1, creates_join_request=true, short expiry.
	CreateInviteLink(ctx context.Context, chatID int64, expiresAt time.Time) (link string, err error)
	RevokeInviteLink(ctx context.Context, chatID int64, link string) error
	ApproveJoinRequest(ctx context.Context, chatID, userID int64) error
	DeclineJoinRequest(ctx context.Context, chatID, userID int64) error
	// Kick removes a member (ban+unban so a future purchase can rejoin).
	Kick(ctx context.Context, chatID, userID int64) error
	// IsMember checks current membership; error = unknown = fail closed.
	IsMember(ctx context.Context, chatID, userID int64) (bool, error)
}
