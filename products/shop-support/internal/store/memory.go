// Package store is the persistence layer. This in-memory implementation
// is for the local demo and tests; production uses Postgres with
// instance_id on every row + RLS (see migrations/schema.sql), following
// the kit/pgstore pattern. Every method takes instanceID and keys are
// instance-prefixed, so cross-instance access is impossible by
// construction here and by RLS in production.
package store

import (
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/mrjvadi/products/shop-support/internal/domain"
)

// Memory is a concurrency-safe in-memory store.
type Memory struct {
	mu         sync.Mutex
	counters   map[string]int
	categories map[string]domain.Category
	products   map[string]domain.Product
	stockItems map[string]domain.StockItem
	carts      map[string][]domain.CartItem // instance|buyer
	orders     map[string]domain.Order
	orderIdem  map[string]string // instance|buyer|key -> order id
	buyers     map[string]domain.Buyer
	tickets    map[string]domain.Ticket
	channels   map[string]domain.ChannelLink // instance|channelID
	drafts     map[string]domain.ImportDraft
	settings   map[string]domain.Settings
}

// NewMemory creates an empty store.
func NewMemory() *Memory {
	return &Memory{
		counters:   map[string]int{},
		categories: map[string]domain.Category{},
		products:   map[string]domain.Product{},
		stockItems: map[string]domain.StockItem{},
		carts:      map[string][]domain.CartItem{},
		orders:     map[string]domain.Order{},
		orderIdem:  map[string]string{},
		buyers:     map[string]domain.Buyer{},
		tickets:    map[string]domain.Ticket{},
		channels:   map[string]domain.ChannelLink{},
		drafts:     map[string]domain.ImportDraft{},
		settings:   map[string]domain.Settings{},
	}
}

func key(instance, id string) string { return instance + "\x00" + id }

// NextID returns a per-instance sequential id like "p3" / "o7".
func (m *Memory) NextID(instance, prefix string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := instance + "\x00" + prefix
	m.counters[k]++
	return fmt.Sprintf("%s%d", prefix, m.counters[k])
}

// --- categories & products ---

func (m *Memory) PutCategory(c domain.Category) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.categories[key(c.InstanceID, c.ID)] = c
}

func (m *Memory) Categories(instance string) []domain.Category {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Category
	for _, c := range m.categories {
		if c.InstanceID == instance {
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (m *Memory) PutProduct(p domain.Product) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.products[key(p.InstanceID, p.ID)] = p
}

// Product returns the product only if it belongs to this instance.
func (m *Memory) Product(instance, id string) (domain.Product, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.products[key(instance, id)]
	return p, ok
}

// Products lists products of one instance, optionally one category/status.
func (m *Memory) Products(instance, categoryID, status string) []domain.Product {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Product
	for _, p := range m.products {
		if p.InstanceID != instance {
			continue
		}
		if categoryID != "" && p.CategoryID != categoryID {
			continue
		}
		if status != "" && p.Status != status {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// CountPublished counts published products (plan cap checks).
func (m *Memory) CountPublished(instance string) int {
	return len(m.Products(instance, "", domain.StatusPublished))
}

// --- digital stock items ---

func (m *Memory) PutStockItem(s domain.StockItem) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stockItems[key(s.InstanceID, s.ID)] = s
}

// AvailableStock counts unreserved digital items of a product.
func (m *Memory) AvailableStock(instance, productID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, s := range m.stockItems {
		if s.InstanceID == instance && s.ProductID == productID && s.OrderID == "" {
			n++
		}
	}
	return n
}

// ReserveStock atomically takes qty items for an order. In Postgres this
// is SELECT ... FOR UPDATE SKIP LOCKED inside the order transaction.
func (m *Memory) ReserveStock(instance, productID, orderID string, qty int) ([]string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var ids []string
	for id, s := range m.stockItems {
		if s.InstanceID == instance && s.ProductID == productID && s.OrderID == "" {
			ids = append(ids, id)
		}
	}
	if len(ids) < qty {
		return nil, false
	}
	sort.Strings(ids)
	var payloads []string
	for _, id := range ids[:qty] {
		s := m.stockItems[id]
		s.OrderID = orderID
		m.stockItems[id] = s
		payloads = append(payloads, s.Payload)
	}
	return payloads, true
}

// ReleaseStock returns an order's reserved items (cancel/expiry).
func (m *Memory) ReleaseStock(instance, orderID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, s := range m.stockItems {
		if s.InstanceID == instance && s.OrderID == orderID {
			s.OrderID = ""
			m.stockItems[id] = s
		}
	}
}

// --- carts ---

func cartKey(instance string, buyer int64) string {
	return fmt.Sprintf("%s\x00%d", instance, buyer)
}

func (m *Memory) Cart(instance string, buyer int64) []domain.CartItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.CartItem(nil), m.carts[cartKey(instance, buyer)]...)
}

func (m *Memory) PutCart(instance string, buyer int64, items []domain.CartItem) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.carts[cartKey(instance, buyer)] = append([]domain.CartItem(nil), items...)
}

func (m *Memory) ClearCart(instance string, buyer int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.carts, cartKey(instance, buyer))
}

// --- orders ---

func (m *Memory) PutOrder(o domain.Order) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders[key(o.InstanceID, o.ID)] = o
	if o.IdempotencyKey != "" {
		m.orderIdem[fmt.Sprintf("%s\x00%d\x00%s", o.InstanceID, o.BuyerID, o.IdempotencyKey)] = o.ID
	}
}

func (m *Memory) Order(instance, id string) (domain.Order, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[key(instance, id)]
	return o, ok
}

// OrderByIdempotency finds the order already created for this key, if any.
func (m *Memory) OrderByIdempotency(instance string, buyer int64, idem string) (domain.Order, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id, ok := m.orderIdem[fmt.Sprintf("%s\x00%d\x00%s", instance, buyer, idem)]
	if !ok {
		return domain.Order{}, false
	}
	o, ok := m.orders[key(instance, id)]
	return o, ok
}

func (m *Memory) Orders(instance string, buyer int64) []domain.Order {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Order
	for _, o := range m.orders {
		if o.InstanceID == instance && (buyer == 0 || o.BuyerID == buyer) {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// CountOrdersSince counts orders created at/after t (monthly plan cap).
func (m *Memory) CountOrdersSince(instance string, t time.Time) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, o := range m.orders {
		if o.InstanceID == instance && !o.CreatedAt.Before(t) && o.Status != domain.OrderCancelled {
			n++
		}
	}
	return n
}

// --- buyers (CRM) ---

func (m *Memory) PutBuyer(b domain.Buyer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.buyers[cartKey(b.InstanceID, b.TelegramID)] = b
}

func (m *Memory) Buyer(instance string, telegramID int64) (domain.Buyer, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.buyers[cartKey(instance, telegramID)]
	return b, ok
}

func (m *Memory) Buyers(instance string) []domain.Buyer {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Buyer
	for _, b := range m.buyers {
		if b.InstanceID == instance {
			out = append(out, b)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FirstSeen.Before(out[j].FirstSeen) })
	return out
}

// --- tickets ---

func (m *Memory) PutTicket(t domain.Ticket) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tickets[key(t.InstanceID, t.ID)] = t
}

func (m *Memory) Ticket(instance, id string) (domain.Ticket, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tickets[key(instance, id)]
	return t, ok
}

func (m *Memory) Tickets(instance string, buyer int64) []domain.Ticket {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Ticket
	for _, t := range m.tickets {
		if t.InstanceID == instance && (buyer == 0 || t.BuyerID == buyer) {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out
}

// --- channel links & import drafts ---

func (m *Memory) PutChannelLink(c domain.ChannelLink) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels[fmt.Sprintf("%s\x00%d", c.InstanceID, c.ChannelID)] = c
}

func (m *Memory) ChannelLink(instance string, channelID int64) (domain.ChannelLink, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.channels[fmt.Sprintf("%s\x00%d", instance, channelID)]
	return c, ok
}

func (m *Memory) PutDraft(d domain.ImportDraft) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.drafts[key(d.InstanceID, d.ID)] = d
}

func (m *Memory) Draft(instance, id string) (domain.ImportDraft, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.drafts[key(instance, id)]
	return d, ok
}

// DraftByPost dedupes re-delivered channel_post updates.
func (m *Memory) DraftByPost(instance string, channelID, postID int64) (domain.ImportDraft, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range m.drafts {
		if d.InstanceID == instance && d.ChannelID == channelID && d.PostID == postID {
			return d, true
		}
	}
	return domain.ImportDraft{}, false
}

func (m *Memory) Drafts(instance, status string) []domain.ImportDraft {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.ImportDraft
	for _, d := range m.drafts {
		if d.InstanceID == instance && (status == "" || d.Status == status) {
			out = append(out, d)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// --- settings ---

func (m *Memory) Settings(instance string) domain.Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.settings[instance]; ok {
		return s
	}
	return domain.DefaultSettings()
}

func (m *Memory) PutSettings(instance string, s domain.Settings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[instance] = s
}
