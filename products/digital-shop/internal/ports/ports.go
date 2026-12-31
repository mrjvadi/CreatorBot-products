// Package ports defines every external boundary of digital-shop. The
// product only ever CALLS these interfaces; it implements none of them:
//
//   - Payments: the shared kit/payments engine (products/kit/payments).
//     Buyer money goes directly to the shop owner's own payment methods.
//     This product must never grow its own payment implementation.
//   - BotPay: platform money/balance (bot subscription) — interface only.
//   - Bus: internal NATS messaging (subjects below) — interface + mock.
//   - Supplier: digital-goods fulfilment — interface + mock. No real
//     supplier is chosen or connected in this build.
//   - Telegram: Bot API surface the UX layer needs.
package ports

import (
	"context"
	"errors"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
)

// ---- kit/payments (shared module, call-only) ----

// PayChoice is one payment method the owner has enabled in kit/payments.
type PayChoice struct {
	Kind  string // wallet | card | stars | ton | tron | gateway kind
	Title string
}

// PaySession is an opened checkout in kit/payments.
type PaySession struct {
	Ref          string // kit/payments reference for this order
	Instructions string // what to show the buyer (card/address/invoice hint)
}

// PayState mirrors kit/payments payment states we react to.
type PayState string

const (
	PayOpen     PayState = "open"
	PayReview   PayState = "review"
	PayHeld     PayState = "held"
	PayPaid     PayState = "paid"
	PayFailed   PayState = "failed"
	PayRefunded PayState = "refunded"
)

// Payments is the slice of the kit/payments Engine this product calls.
// Real wiring: payments.New(payments.Config{...}) with an Orders adapter
// whose Payable/Settle/Paid map onto this product's orders (see README).
// Refund goes through the same engine, back to the buyer from the owner —
// it is not platform escrow; the platform never held the money.
type Payments interface {
	Choices(ctx context.Context, instanceID string, userID int64) ([]PayChoice, error)
	Open(ctx context.Context, instanceID, orderID string, userID int64, amount domain.Money, kind string) (PaySession, error)
	// Check is the buyer's "I paid" button / status poll. Idempotent.
	Check(ctx context.Context, instanceID, orderID string) (PayState, error)
	// Refund returns a paid order's money to the buyer via the owner.
	// Idempotent per orderID.
	Refund(ctx context.Context, instanceID, orderID, reason string) error
}

// ---- botpay (platform money, call-only) ----

// BotPay exposes platform balance/subscription state. Buyer money never
// passes through here; this is only for the owner's bot subscription.
type BotPay interface {
	SubscriptionActive(ctx context.Context, instanceID string) (paid bool, until time.Time, err error)
}

// ---- NATS bus ----

// Subjects used on the internal bus. Every payload carries instance_id,
// order_id, idempotency_key, timestamp and contract version.
const (
	SubjectOrderPaid      = "evt.v1.digitalshop.order.paid"
	SubjectOrderDelivered = "evt.v1.digitalshop.order.delivered"
	SubjectOrderFailed    = "evt.v1.digitalshop.order.failed"
	SubjectOrderRefunded  = "evt.v1.digitalshop.order.refunded"
	SubjectOrderUncertain = "evt.v1.digitalshop.order.uncertain"
	SubjectCatalogChanged = "evt.v1.digitalshop.catalog.changed"
)

// Event is the bus envelope.
type Event struct {
	Subject        string
	InstanceID     string
	OrderID        string
	IdempotencyKey string
	Version        int
	At             time.Time
	Data           map[string]string // never contains secrets or supplier names
}

// Bus is the NATS boundary: publish events, request/reply where an answer
// is required. Production adapter uses nats.go with service HMAC identity
// and subject ACLs; tests use fakes.FakeBus.
type Bus interface {
	Publish(ctx context.Context, ev Event) error
	Request(ctx context.Context, subject string, ev Event) (Event, error)
}

// ---- Supplier ----

// Supplier errors are typed; the distinction is the financial-safety core:
//   - ErrRejected: definite failure, refund immediately.
//   - ErrUnavailable: failed BEFORE sending; safe to retry/fail over.
//   - ErrUncertain: timeout AFTER sending; never re-place blindly, only
//     poll Status until the deadline, then refund.
var (
	ErrRejected    = errors.New("supplier rejected")
	ErrUnavailable = errors.New("supplier unavailable before send")
	ErrUncertain   = errors.New("supplier outcome uncertain")
)

// SupplierOrder is one fulfilment request. ClientRef is always our order
// id, so the supplier can dedupe retries.
type SupplierOrder struct {
	ClientRef string
	SKU       domain.SKU
	Recipient string
}

// SupplierReceipt is a confirmed delivery.
type SupplierReceipt struct {
	Secret string // gift/SMS code, if any (sensitive: mask in logs)
	Note   string // e.g. reserved number
}

// SupplierState is what Status reports for an uncertain order.
type SupplierState string

const (
	SupplierDelivered SupplierState = "delivered"
	SupplierFailed    SupplierState = "failed"
	SupplierPending   SupplierState = "pending"
	SupplierUnknown   SupplierState = "unknown"
)

// Supplier is the fulfilment boundary. NO real supplier is selected or
// connected; the only implementation in this build is fakes.MockSupplier.
// Whether supply is the owner's own supplier account or a platform supply
// service is an open user decision (see README) — this interface supports
// either without changing the shop logic.
type Supplier interface {
	Place(ctx context.Context, instanceID string, req SupplierOrder) (SupplierReceipt, error)
	Status(ctx context.Context, instanceID, clientRef string) (SupplierState, SupplierReceipt, error)
}

// ---- Telegram ----

// Button is one inline button. Style/CustomEmojiID are Premium/API
// enhancements: set only when supported, always with a plain fallback —
// meaning is never carried by colour or emoji alone.
type Button struct {
	Text          string
	CallbackData  string
	Style         string // e.g. "primary"/"danger" where the API supports it; "" = plain
	CustomEmojiID string // premium custom emoji id; "" = plain text emoji
}

// Message is a rendered bot page.
type Message struct {
	Text    string
	Buttons [][]Button // rows, max 2 per row for fa/long labels
}

// Telegram is the Bot API slice the UX layer uses. Navigation edits the
// same message; receipts/delivery are new messages (UX standard §1).
type Telegram interface {
	Send(ctx context.Context, chatID int64, msg Message) (messageID int64, err error)
	Edit(ctx context.Context, chatID, messageID int64, msg Message) error
	AnswerCallback(ctx context.Context, callbackID, text string) error
	Delete(ctx context.Context, chatID, messageID int64) error
}
