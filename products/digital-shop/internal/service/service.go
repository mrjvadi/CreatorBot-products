// Package service is the shop engine: catalog, quotes, orders, delivery
// and refunds. Safety rules enforced here (new-product checklist):
//
//   - Tenant isolation: every call is scoped by instance_id; a record from
//     another instance is indistinguishable from "not found".
//   - Fail-closed: delivery only after kit/payments confirms payment;
//     any doubt means refund or manual review, never free delivery.
//   - Idempotency: order creation by (instance, idempotency_key), payment
//     confirmation and delivery by compare-and-set state moves, supplier
//     placement by client_ref = order id.
//   - Caps + rate limits per buyer and per shop; free plan caps are hard.
//   - No buyer-money intermediation: payment goes buyer -> shop owner via
//     kit/payments; refunds go owner -> buyer via the same module. The
//     platform holds nothing and takes no sales cut.
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
	"github.com/mrjvadi/products/digital-shop/internal/mask"
	"github.com/mrjvadi/products/digital-shop/internal/ports"
	"github.com/mrjvadi/products/digital-shop/internal/ratelimit"
	"github.com/mrjvadi/products/digital-shop/internal/store"
)

// Config wires the service. All ports are interfaces; production adapters
// (NATS, kit/payments engine, real supplier) plug in here.
type Config struct {
	Store    store.Store
	Payments ports.Payments // shared kit/payments — call only
	Supplier ports.Supplier // mock in this build; no real supplier
	Bus      ports.Bus      // NATS
	BotPay   ports.BotPay   // platform subscription state only
	Log      *slog.Logger
	Now      func() time.Time
	// QuoteTTL locks the buyer price (design: 90s).
	QuoteTTL time.Duration
	// UncertainDeadline: after this, an unresolved uncertain order is
	// refunded automatically (design proposal: 15m for stars/premium).
	UncertainDeadline time.Duration
}

type Service struct {
	cfg     Config
	limiter *ratelimit.Limiter
}

func New(cfg Config) *Service {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.QuoteTTL == 0 {
		cfg.QuoteTTL = 90 * time.Second
	}
	if cfg.UncertainDeadline == 0 {
		cfg.UncertainDeadline = 15 * time.Minute
	}
	if cfg.Log == nil {
		cfg.Log = slog.Default()
	}
	return &Service{cfg: cfg, limiter: ratelimit.New(10, 0.5)}
}

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

// Catalog returns enabled listings joined with their SKU for one instance.
type CatalogItem struct {
	SKU     domain.SKU
	Listing domain.Listing
}

func (s *Service) Catalog(instanceID string, cat domain.Category) []CatalogItem {
	var out []CatalogItem
	for _, l := range s.cfg.Store.Listings(instanceID) {
		if !l.Enabled {
			continue
		}
		sku, ok := domain.SKUByID(l.SKUID)
		if !ok || (cat != "" && sku.Category != cat) {
			continue
		}
		if sku.NeedsPrice && !l.PriceVerified {
			continue // placeholder price is never sellable
		}
		out = append(out, CatalogItem{SKU: sku, Listing: l})
	}
	return out
}

// Quote issues a short-lived price lock. Recipient is required (and
// shape-checked) for username-delivered goods.
func (s *Service) Quote(instanceID string, buyerID int64, skuID, recipient string) (domain.Quote, error) {
	inst, ok := s.cfg.Store.Instance(instanceID)
	if !ok {
		return domain.Quote{}, domain.ErrNotFound
	}
	l, ok := s.cfg.Store.Listing(instanceID, skuID)
	if !ok || !l.Enabled {
		return domain.Quote{}, domain.ErrSKUUnavailable
	}
	sku, _ := domain.SKUByID(skuID)
	if sku.NeedsPrice && !l.PriceVerified {
		return domain.Quote{}, domain.ErrSKUUnavailable // price guard
	}
	if err := s.requireEntitlement(instanceID, inst); err != nil {
		return domain.Quote{}, err
	}
	if sku.Delivery == domain.DeliverToUsername {
		if err := domain.ValidateRecipient(recipient); err != nil {
			return domain.Quote{}, err
		}
	}
	maxOrder, daily, buyerDaily := domain.Caps(inst.Plan, s.cfg.Store.Settings(instanceID))
	if l.Price.Minor > maxOrder {
		return domain.Quote{}, domain.ErrCapExceeded
	}
	shopCount, buyerCount := s.cfg.Store.CountOrdersSince(instanceID, buyerID, s.cfg.Now().Add(-24*time.Hour))
	if shopCount >= daily || buyerCount >= buyerDaily {
		return domain.Quote{}, domain.ErrCapExceeded
	}
	q := domain.Quote{
		ID: newID("q_"), InstanceID: instanceID, SKUID: skuID, BuyerID: buyerID,
		Recipient: recipient, Price: l.Price, ExpiresAt: s.cfg.Now().Add(s.cfg.QuoteTTL),
	}
	s.cfg.Store.PutQuote(q)
	return q, nil
}

// CreateOrder turns a quote into an order, idempotently: replaying the
// same idempotency key returns the same order, never a second charge.
func (s *Service) CreateOrder(instanceID string, buyerID int64, quoteID, idemKey string) (domain.Order, error) {
	if !s.limiter.Allow(instanceID + "/" + fmt.Sprint(buyerID)) {
		return domain.Order{}, domain.ErrCapExceeded
	}
	q, ok := s.cfg.Store.Quote(instanceID, quoteID)
	if !ok || q.BuyerID != buyerID {
		return domain.Order{}, domain.ErrNotFound
	}
	if q.Expired(s.cfg.Now()) {
		return domain.Order{}, domain.ErrQuoteExpired
	}
	sku, _ := domain.SKUByID(q.SKUID)
	now := s.cfg.Now()
	o := domain.Order{
		ID: newID("ord_"), InstanceID: instanceID, SKUID: q.SKUID, Category: sku.Category,
		BuyerID: buyerID, Recipient: q.Recipient, Price: q.Price,
		State: domain.StateQuoted, IdempotencyKey: idemKey,
		CreatedAt: now, UpdatedAt: now,
	}
	created, _ := s.cfg.Store.CreateOrder(o)
	return created, nil
}

// OpenPayment starts checkout in the shared kit/payments module. The money
// path is buyer -> shop owner; this product only calls the interface.
func (s *Service) OpenPayment(ctx context.Context, instanceID, orderID string, buyerID int64, kind string) (ports.PaySession, error) {
	o, ok := s.cfg.Store.Order(instanceID, orderID)
	if !ok || o.BuyerID != buyerID {
		return ports.PaySession{}, domain.ErrNotFound
	}
	if o.State == domain.StateAwaitingPayment && o.PaymentRef != "" {
		// replay: same checkout, no second payment session
		return ports.PaySession{Ref: o.PaymentRef}, nil
	}
	if o.State != domain.StateQuoted {
		return ports.PaySession{}, domain.ErrInvalidState
	}
	sess, err := s.cfg.Payments.Open(ctx, instanceID, orderID, buyerID, o.Price, kind)
	if err != nil {
		return ports.PaySession{}, err
	}
	if !s.cfg.Store.Transition(instanceID, orderID, domain.StateQuoted, domain.StateAwaitingPayment, func(o *domain.Order) {
		o.PaymentRef = sess.Ref
	}) {
		return ports.PaySession{}, domain.ErrInvalidState
	}
	return sess, nil
}

// ConfirmPaymentAndDeliver is the fail-closed core: it asks kit/payments
// whether the order is really paid, and only then places the supplier
// order. Safe to call repeatedly (double-tap, webhook + button race):
// state moves are compare-and-set, so delivery happens at most once.
func (s *Service) ConfirmPaymentAndDeliver(ctx context.Context, instanceID, orderID string, buyerID int64) (domain.Order, error) {
	o, ok := s.cfg.Store.Order(instanceID, orderID)
	if !ok || o.BuyerID != buyerID {
		return domain.Order{}, domain.ErrNotFound
	}
	if o.State.Final() || o.State == domain.StateUncertain || o.State == domain.StateManualReview {
		return o, nil // already decided; idempotent replay
	}
	state, err := s.cfg.Payments.Check(ctx, instanceID, orderID)
	if err != nil {
		return o, err // fail-closed: no confirmation, no delivery
	}
	if state != ports.PayPaid {
		return o, nil // still pending; caller shows "not confirmed yet"
	}
	// awaiting_payment -> paid -> placing, each exactly once.
	s.cfg.Store.Transition(instanceID, orderID, domain.StateAwaitingPayment, domain.StatePaid, nil)
	if !s.cfg.Store.Transition(instanceID, orderID, domain.StatePaid, domain.StatePlacing, nil) {
		cur, _ := s.cfg.Store.Order(instanceID, orderID)
		return cur, nil // another caller is placing it
	}
	s.publish(ctx, ports.SubjectOrderPaid, instanceID, orderID)
	return s.place(ctx, instanceID, orderID)
}

// place calls the supplier once (client_ref = order id) and resolves the
// order: delivered, refunded on definite failure, or uncertain.
func (s *Service) place(ctx context.Context, instanceID, orderID string) (domain.Order, error) {
	o, _ := s.cfg.Store.Order(instanceID, orderID)
	sku, _ := domain.SKUByID(o.SKUID)
	receipt, err := s.cfg.Supplier.Place(ctx, instanceID, ports.SupplierOrder{
		ClientRef: orderID, SKU: sku, Recipient: o.Recipient,
	})
	switch {
	case err == nil:
		s.cfg.Store.Transition(instanceID, orderID, domain.StatePlacing, domain.StateDelivered, func(o *domain.Order) {
			o.DeliverySecret = receipt.Secret
			o.DeliveryNote = receipt.Note
			o.DeliveredAt = s.cfg.Now()
		})
		s.publish(ctx, ports.SubjectOrderDelivered, instanceID, orderID)
	case errors.Is(err, ports.ErrUncertain):
		// Never re-place blindly: poll Status until the deadline.
		s.cfg.Store.Transition(instanceID, orderID, domain.StatePlacing, domain.StateUncertain, func(o *domain.Order) {
			o.FailReason = "supplier_uncertain"
		})
		s.publish(ctx, ports.SubjectOrderUncertain, instanceID, orderID)
		s.cfg.Log.Warn("order uncertain", "instance", instanceID, "order", orderID,
			"recipient", mask.Username(o.Recipient))
	default: // rejected or unavailable-before-send: definite failure
		reason := "supplier_rejected"
		if errors.Is(err, ports.ErrUnavailable) {
			reason = "supplier_unavailable"
		}
		s.refund(ctx, instanceID, orderID, domain.StatePlacing, reason)
	}
	cur, _ := s.cfg.Store.Order(instanceID, orderID)
	return cur, nil
}

// requireEntitlement is fail-closed for paid plans: botpay must confirm
// the subscription. Free plan needs no paid entitlement (ads plan).
func (s *Service) requireEntitlement(instanceID string, inst domain.Instance) error {
	if inst.Plan != domain.PlanPaid {
		return nil
	}
	if s.cfg.BotPay == nil {
		return domain.ErrSKUUnavailable
	}
	paid, until, err := s.cfg.BotPay.SubscriptionActive(context.Background(), instanceID)
	if err != nil || !paid || (!until.IsZero() && s.cfg.Now().After(until)) {
		return domain.ErrSKUUnavailable
	}
	return nil
}

// refund returns the buyer's money via kit/payments (owner -> buyer) and
// only then closes the order. If the refund itself fails, the order is
// NOT closed as refunded: it moves to manual_review and RetryRefund can
// complete it. kit/payments Refund is idempotent per order.
func (s *Service) refund(ctx context.Context, instanceID, orderID string, from domain.OrderState, reason string) {
	if s.cfg.Payments == nil {
		s.cfg.Store.Transition(instanceID, orderID, from, domain.StateManualReview, func(o *domain.Order) {
			o.FailReason = "refund_failed:no_payments_wiring"
		})
		s.publish(ctx, ports.SubjectOrderFailed, instanceID, orderID)
		return
	}
	if err := s.cfg.Payments.Refund(ctx, instanceID, orderID, reason); err != nil {
		s.cfg.Log.Error("refund failed, manual review", "instance", instanceID, "order", orderID)
		if from != domain.StateManualReview {
			s.cfg.Store.Transition(instanceID, orderID, from, domain.StateManualReview, func(o *domain.Order) {
				o.FailReason = "refund_failed:" + reason
			})
		}
		s.publish(ctx, ports.SubjectOrderFailed, instanceID, orderID)
		return
	}
	if s.cfg.Store.Transition(instanceID, orderID, from, domain.StateFailedRefunded, func(o *domain.Order) {
		o.FailReason = reason
	}) {
		s.publish(ctx, ports.SubjectOrderRefunded, instanceID, orderID)
	}
}

// RetryRefund completes a refund that previously failed (manual_review).
func (s *Service) RetryRefund(ctx context.Context, instanceID, orderID string) (domain.Order, error) {
	o, ok := s.cfg.Store.Order(instanceID, orderID)
	if !ok {
		return domain.Order{}, domain.ErrNotFound
	}
	if o.State != domain.StateManualReview {
		return o, nil
	}
	s.refund(ctx, instanceID, orderID, domain.StateManualReview, "refund_retry")
	cur, _ := s.cfg.Store.Order(instanceID, orderID)
	return cur, nil
}

// ResolveUncertain polls the supplier for an uncertain order. Called by a
// ticker in production. Past the deadline with no confirmed delivery, the
// buyer is refunded in full — the buyer never waits on our supplier dispute.
func (s *Service) ResolveUncertain(ctx context.Context, instanceID, orderID string) (domain.Order, error) {
	o, ok := s.cfg.Store.Order(instanceID, orderID)
	if !ok {
		return domain.Order{}, domain.ErrNotFound
	}
	if o.State != domain.StateUncertain {
		return o, nil
	}
	state, receipt, err := s.cfg.Supplier.Status(ctx, instanceID, orderID)
	if err == nil {
		switch state {
		case ports.SupplierDelivered:
			s.cfg.Store.Transition(instanceID, orderID, domain.StateUncertain, domain.StateDelivered, func(o *domain.Order) {
				o.DeliverySecret = receipt.Secret
				o.DeliveryNote = receipt.Note
				o.DeliveredAt = s.cfg.Now()
			})
			s.publish(ctx, ports.SubjectOrderDelivered, instanceID, orderID)
			cur, _ := s.cfg.Store.Order(instanceID, orderID)
			return cur, nil
		case ports.SupplierFailed:
			s.refund(ctx, instanceID, orderID, domain.StateUncertain, "supplier_failed")
			cur, _ := s.cfg.Store.Order(instanceID, orderID)
			return cur, nil
		}
	}
	if s.cfg.Now().Sub(o.UpdatedAt) > s.cfg.UncertainDeadline {
		s.refund(ctx, instanceID, orderID, domain.StateUncertain, "uncertain_deadline")
	}
	cur, _ := s.cfg.Store.Order(instanceID, orderID)
	return cur, nil
}

// BuyerOrders lists one buyer's orders inside one instance only.
func (s *Service) BuyerOrders(instanceID string, buyerID int64) []domain.Order {
	var out []domain.Order
	for _, o := range s.cfg.Store.Orders(instanceID) {
		if o.BuyerID == buyerID {
			out = append(out, o)
		}
	}
	return out
}

// OrderForBuyer fetches an order with ownership + instance checks; a forged
// id from another buyer/instance is simply "not found".
func (s *Service) OrderForBuyer(instanceID, orderID string, buyerID int64) (domain.Order, bool) {
	o, ok := s.cfg.Store.Order(instanceID, orderID)
	if !ok || o.BuyerID != buyerID {
		return domain.Order{}, false
	}
	return o, true
}

func (s *Service) publish(ctx context.Context, subject, instanceID, orderID string) {
	if s.cfg.Bus == nil {
		return
	}
	// Event data carries ids only — never secrets, recipients or supplier data.
	_ = s.cfg.Bus.Publish(ctx, ports.Event{
		Subject: subject, InstanceID: instanceID, OrderID: orderID,
		IdempotencyKey: orderID + ":" + subject, Version: 1, At: s.cfg.Now(),
	})
}
