package service

import (
	"context"
	"time"

	"github.com/mrjvadi/products/shop-support/internal/domain"
	"github.com/mrjvadi/products/shop-support/internal/ports"
)

// AddToCart adds one unit, validating the product belongs to this
// instance, is published and in stock. Price is always read from the
// store at checkout — never from a callback or the client.
func (s *Service) AddToCart(instance string, buyer int64, productID string) error {
	p, err := s.Product(instance, productID)
	if err != nil {
		return err
	}
	if p.Status != domain.StatusPublished {
		return ErrNotFound
	}
	if stock := s.EffectiveStock(p); stock == 0 {
		return ErrOutOfStock
	}
	items := s.Store.Cart(instance, buyer)
	for i := range items {
		if items[i].ProductID == productID {
			if items[i].Qty >= MaxQtyPerLine {
				return ErrInvalid
			}
			items[i].Qty++
			s.Store.PutCart(instance, buyer, items)
			return nil
		}
	}
	if len(items) >= MaxCartLines {
		return ErrInvalid
	}
	s.Store.PutCart(instance, buyer, append(items, domain.CartItem{ProductID: productID, Qty: 1}))
	return nil
}

// CartLine is a priced cart line for display/checkout summary.
type CartLine struct {
	Product domain.Product
	Qty     int
	LineSum int64
}

// Cart returns priced lines and the total in the cart's currency.
// Mixed-currency carts are rejected at checkout.
func (s *Service) Cart(instance string, buyer int64) (lines []CartLine, total int64, currency string) {
	for _, item := range s.Store.Cart(instance, buyer) {
		p, ok := s.Store.Product(instance, item.ProductID)
		if !ok || p.Status != domain.StatusPublished {
			continue // stale line: product archived since; silently dropped
		}
		lines = append(lines, CartLine{Product: p, Qty: item.Qty, LineSum: p.Price * int64(item.Qty)})
		total += p.Price * int64(item.Qty)
		currency = p.Currency
	}
	return lines, total, currency
}

// SetCartQty sets one cart line's quantity (0 removes the line). Stock and
// per-line caps are re-checked; price is always read from the store.
func (s *Service) SetCartQty(instance string, buyer int64, productID string, qty int) error {
	if qty < 0 || qty > MaxQtyPerLine {
		return ErrInvalid
	}
	items := s.Store.Cart(instance, buyer)
	out := items[:0]
	found := false
	for _, it := range items {
		if it.ProductID != productID {
			out = append(out, it)
			continue
		}
		found = true
		if qty == 0 {
			continue
		}
		p, err := s.Product(instance, productID)
		if err != nil || p.Status != domain.StatusPublished {
			return ErrNotFound
		}
		if stock := s.EffectiveStock(p); stock >= 0 && stock < qty {
			return ErrOutOfStock
		}
		it.Qty = qty
		out = append(out, it)
	}
	if !found {
		return ErrNotFound
	}
	s.Store.PutCart(instance, buyer, out)
	return nil
}

// ClearCart empties the buyer's cart.
func (s *Service) ClearCart(instance string, buyer int64) {
	s.Store.ClearCart(instance, buyer)
}

// ResumePayment returns a pending order with its payment instructions so
// the buyer can finish paying after leaving the payment page. Ownership
// is checked; instructions stored at order creation are reused, and only
// legacy orders without them re-open payment through kit/payments.
func (s *Service) ResumePayment(ctx context.Context, instance, orderID string, buyer int64) (domain.Order, string, error) {
	order, ok := s.Store.Order(instance, orderID)
	if !ok || order.BuyerID != buyer {
		return domain.Order{}, "", ErrNotFound
	}
	if order.Status != domain.OrderPendingPayment {
		return order, "", ErrState
	}
	if order.PayInstructions != "" {
		return order, order.PayInstructions, nil
	}
	payRef, instructions, err := s.Pay.Open(ctx, instance, order.ID, buyer, order.Total, order.Currency)
	if err != nil {
		return order, "", err
	}
	order.PayRef = payRef
	order.PayInstructions = instructions
	s.Store.PutOrder(order)
	return order, instructions, nil
}

// ConfirmOrder creates the order from the cart and opens payment through
// kit/payments (ports.PayEngine). It is idempotent per
// (instance, buyer, idempotencyKey): a double tap or retried callback
// returns the same order and never opens a second payment.
//
// Money goes directly to the seller's kit/payments methods. The platform
// holds nothing, takes no commission, and there is no escrow.
func (s *Service) ConfirmOrder(ctx context.Context, instance string, buyer int64, idempotencyKey string) (domain.Order, string, error) {
	if idempotencyKey == "" || len(idempotencyKey) > 128 {
		return domain.Order{}, "", ErrInvalid
	}
	if existing, ok := s.Store.OrderByIdempotency(instance, buyer, idempotencyKey); ok {
		return existing, "", nil
	}
	plan, err := s.plan(ctx, instance) // fail-closed
	if err != nil {
		return domain.Order{}, "", err
	}
	if plan.MaxOrdersMonth >= 0 {
		monthStart := time.Date(s.now().Year(), s.now().Month(), 1, 0, 0, 0, 0, s.now().Location())
		if s.Store.CountOrdersSince(instance, monthStart) >= plan.MaxOrdersMonth {
			return domain.Order{}, "", ErrPlanLimit
		}
	}
	lines, total, currency := s.Cart(instance, buyer)
	if len(lines) == 0 {
		return domain.Order{}, "", ErrInvalid
	}
	for _, l := range lines {
		if l.Product.Currency != currency {
			return domain.Order{}, "", ErrInvalid // mixed currency
		}
		if stock := s.EffectiveStock(l.Product); stock >= 0 && stock < l.Qty {
			return domain.Order{}, "", ErrOutOfStock
		}
	}

	order := domain.Order{
		ID: s.Store.NextID(instance, "o"), InstanceID: instance, BuyerID: buyer,
		Total: total, Currency: currency, Status: domain.OrderPendingPayment,
		IdempotencyKey: idempotencyKey, CreatedAt: s.now(),
	}
	for _, l := range lines {
		order.Items = append(order.Items, domain.OrderItem{
			ProductID: l.Product.ID, Title: l.Product.Title("fa"),
			UnitPrice: l.Product.Price, Qty: l.Qty, Delivery: l.Product.Delivery,
		})
	}
	// Reserve counted/digital stock before opening payment; release on
	// any failure so stock is never leaked.
	if err := s.reserveStock(&order); err != nil {
		return domain.Order{}, "", err
	}
	s.Store.PutOrder(order)

	payRef, instructions, err := s.Pay.Open(ctx, instance, order.ID, buyer, total, currency)
	if err != nil {
		s.releaseStock(&order)
		order.Status = domain.OrderCancelled
		s.Store.PutOrder(order)
		return domain.Order{}, "", err
	}
	order.PayRef = payRef
	order.PayInstructions = instructions
	s.Store.PutOrder(order)
	s.Store.ClearCart(instance, buyer)
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.order.created", BuyerID: buyer, RefID: order.ID, Amount: total, Currency: currency})
	return order, instructions, nil
}

func (s *Service) reserveStock(order *domain.Order) error {
	for _, item := range order.Items {
		p, _ := s.Store.Product(order.InstanceID, item.ProductID)
		if p.Delivery == domain.DeliveryDigital {
			payloads, ok := s.Store.ReserveStock(order.InstanceID, p.ID, order.ID, item.Qty)
			if !ok {
				s.releaseStock(order)
				return ErrOutOfStock
			}
			order.DeliveredItems = append(order.DeliveredItems, payloads...)
		} else if p.Stock >= 0 {
			if p.Stock < item.Qty {
				s.releaseStock(order)
				return ErrOutOfStock
			}
			p.Stock -= item.Qty
			s.Store.PutProduct(p)
		}
	}
	return nil
}

func (s *Service) releaseStock(order *domain.Order) {
	s.Store.ReleaseStock(order.InstanceID, order.ID)
	order.DeliveredItems = nil
	for _, item := range order.Items {
		p, ok := s.Store.Product(order.InstanceID, item.ProductID)
		if ok && p.Delivery == domain.DeliveryManual && p.Stock >= 0 && order.Status != domain.OrderPaid {
			p.Stock += item.Qty
			s.Store.PutProduct(p)
		}
	}
}

// CheckPayment asks kit/payments for the verdict and, when paid, settles
// the order exactly once (idempotent): CRM buyer totals, first-purchase
// event, digital delivery payloads, manual orders queued for the owner.
func (s *Service) CheckPayment(ctx context.Context, instance, orderID string, buyer int64) (domain.Order, bool, error) {
	order, ok := s.Store.Order(instance, orderID)
	if !ok || (buyer != 0 && order.BuyerID != buyer) {
		return domain.Order{}, false, ErrNotFound
	}
	if order.Status == domain.OrderPaid || order.Status == domain.OrderDelivering || order.Status == domain.OrderDelivered {
		return order, true, nil // already settled; never settle twice
	}
	if order.Status != domain.OrderPendingPayment {
		return order, false, ErrState
	}
	paid, err := s.Pay.Check(ctx, instance, order.PayRef)
	if err != nil {
		return order, false, err // fail-closed: not paid until kit says so
	}
	if !paid {
		return order, false, nil
	}
	order.PaidAt = s.now()
	manual := false
	for _, item := range order.Items {
		if item.Delivery == domain.DeliveryManual {
			manual = true
		}
	}
	if manual {
		order.Status = domain.OrderDelivering
	} else {
		order.Status = domain.OrderDelivered
	}
	s.Store.PutOrder(order)

	b := s.TouchBuyer(instance, order.BuyerID, "")
	first := b.OrdersCount == 0
	b.OrdersCount++
	b.TotalSpent += order.Total
	if first {
		b.FirstPurchaseAt = s.now()
	}
	s.Store.PutBuyer(b)

	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.order.paid", BuyerID: order.BuyerID, RefID: order.ID, Amount: order.Total, Currency: order.Currency})
	if first {
		s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.buyer.first_purchase", BuyerID: order.BuyerID, RefID: order.ID, Amount: order.Total, Currency: order.Currency})
	}
	if order.Status == domain.OrderDelivered {
		s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.order.delivered", BuyerID: order.BuyerID, RefID: order.ID})
	}
	return order, true, nil
}

// DeliverManual completes a manual order (owner, panel/bot) with an
// optional tracking code.
func (s *Service) DeliverManual(ctx context.Context, instance, orderID, trackingCode string) (domain.Order, error) {
	order, ok := s.Store.Order(instance, orderID)
	if !ok {
		return domain.Order{}, ErrNotFound
	}
	if order.Status != domain.OrderDelivering {
		return domain.Order{}, ErrState
	}
	order.Status = domain.OrderDelivered
	order.TrackingCode = trackingCode
	s.Store.PutOrder(order)
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.order.delivered", BuyerID: order.BuyerID, RefID: order.ID})
	return order, nil
}

// CancelOrder cancels an unpaid order and releases reserved stock.
// Paid orders are never cancelled here: refunds are the seller's own
// kit/payments operation, since the money is already theirs.
func (s *Service) CancelOrder(ctx context.Context, instance, orderID string) error {
	order, ok := s.Store.Order(instance, orderID)
	if !ok {
		return ErrNotFound
	}
	if order.Status != domain.OrderPendingPayment {
		return ErrState
	}
	s.releaseStock(&order)
	order.Status = domain.OrderCancelled
	s.Store.PutOrder(order)
	s.emit(ctx, ports.Event{InstanceID: instance, Type: "shop.order.cancelled", BuyerID: order.BuyerID, RefID: order.ID})
	return nil
}

// Orders lists orders of one instance (buyer=0 => all, panel view).
func (s *Service) Orders(instance string, buyer int64) []domain.Order {
	return s.Store.Orders(instance, buyer)
}

// Order returns one order, enforcing buyer ownership when buyer != 0.
func (s *Service) Order(instance, orderID string, buyer int64) (domain.Order, error) {
	o, ok := s.Store.Order(instance, orderID)
	if !ok || (buyer != 0 && o.BuyerID != buyer) {
		return domain.Order{}, ErrNotFound
	}
	return o, nil
}
