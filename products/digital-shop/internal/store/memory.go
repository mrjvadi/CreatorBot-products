// Package store is the persistence boundary. This build ships an
// in-memory implementation with the exact contract the Postgres version
// must keep: instance_id on every record, every lookup scoped by it,
// unique keys compound with instance_id, and compare-and-set state moves.
// Production swaps this for Postgres + RLS behind the same interface.
package store

import (
	"sync"
	"time"

	"github.com/mrjvadi/products/digital-shop/internal/domain"
)

// Store is what the service layer needs. Every method takes instanceID and
// must never return another instance's data.
type Store interface {
	PutInstance(domain.Instance)
	Instance(id string) (domain.Instance, bool)

	PutListings(instanceID string, ls []domain.Listing)
	Listings(instanceID string) []domain.Listing
	Listing(instanceID, skuID string) (domain.Listing, bool)
	SaveListing(domain.Listing) error

	Settings(instanceID string) domain.Settings
	SaveSettings(domain.Settings)

	PutQuote(domain.Quote)
	Quote(instanceID, id string) (domain.Quote, bool)

	// CreateOrder inserts, or returns the existing order when the
	// (instance, idempotency_key) pair already exists.
	CreateOrder(domain.Order) (domain.Order, bool)
	Order(instanceID, id string) (domain.Order, bool)
	Orders(instanceID string) []domain.Order
	// Transition moves state from->to only if current == from and the move
	// is legal; mutate runs under the same lock. Returns false otherwise.
	Transition(instanceID, id string, from, to domain.OrderState, mutate func(*domain.Order)) bool
	CountOrdersSince(instanceID string, buyerID int64, since time.Time) (shop, buyer int)
}

type Memory struct {
	mu        sync.Mutex
	instances map[string]domain.Instance
	listings  map[string]map[string]domain.Listing // instance -> sku
	settings  map[string]domain.Settings
	quotes    map[string]domain.Quote // instance+"\x00"+id
	orders    map[string]*domain.Order
	byIdem    map[string]string // instance+"\x00"+key -> order id
}

func NewMemory() *Memory {
	return &Memory{
		instances: map[string]domain.Instance{},
		listings:  map[string]map[string]domain.Listing{},
		settings:  map[string]domain.Settings{},
		quotes:    map[string]domain.Quote{},
		orders:    map[string]*domain.Order{},
		byIdem:    map[string]string{},
	}
}

func key(instance, id string) string { return instance + "\x00" + id }

func (m *Memory) PutInstance(i domain.Instance) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.instances[i.ID] = i
	if _, ok := m.listings[i.ID]; !ok {
		m.listings[i.ID] = map[string]domain.Listing{}
		for _, l := range domain.DefaultListings(i.ID) {
			m.listings[i.ID][l.SKUID] = l
		}
	}
	if _, ok := m.settings[i.ID]; !ok {
		m.settings[i.ID] = domain.DefaultSettings(i.ID)
	}
}

func (m *Memory) Instance(id string) (domain.Instance, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i, ok := m.instances[id]
	return i, ok
}

func (m *Memory) PutListings(instanceID string, ls []domain.Listing) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listings[instanceID] == nil {
		m.listings[instanceID] = map[string]domain.Listing{}
	}
	for _, l := range ls {
		l.InstanceID = instanceID
		m.listings[instanceID][l.SKUID] = l
	}
}

func (m *Memory) Listings(instanceID string) []domain.Listing {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Listing
	for _, l := range m.listings[instanceID] {
		out = append(out, l)
	}
	// stable shelf order
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Sort < out[i].Sort {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func (m *Memory) Listing(instanceID, skuID string) (domain.Listing, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l, ok := m.listings[instanceID][skuID]
	return l, ok
}

func (m *Memory) SaveListing(l domain.Listing) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.instances[l.InstanceID]; !ok {
		return domain.ErrNotFound
	}
	if m.listings[l.InstanceID] == nil {
		m.listings[l.InstanceID] = map[string]domain.Listing{}
	}
	m.listings[l.InstanceID][l.SKUID] = l
	return nil
}

func (m *Memory) Settings(instanceID string) domain.Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.settings[instanceID]; ok {
		return s
	}
	return domain.DefaultSettings(instanceID)
}

func (m *Memory) SaveSettings(s domain.Settings) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[s.InstanceID] = s
}

func (m *Memory) PutQuote(q domain.Quote) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.quotes[key(q.InstanceID, q.ID)] = q
}

func (m *Memory) Quote(instanceID, id string) (domain.Quote, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	q, ok := m.quotes[key(instanceID, id)]
	return q, ok
}

func (m *Memory) CreateOrder(o domain.Order) (domain.Order, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if existingID, ok := m.byIdem[key(o.InstanceID, o.IdempotencyKey)]; ok {
		return *m.orders[key(o.InstanceID, existingID)], false
	}
	cp := o
	m.orders[key(o.InstanceID, o.ID)] = &cp
	m.byIdem[key(o.InstanceID, o.IdempotencyKey)] = o.ID
	return cp, true
}

func (m *Memory) Order(instanceID, id string) (domain.Order, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[key(instanceID, id)]
	if !ok {
		return domain.Order{}, false
	}
	return *o, true
}

func (m *Memory) Orders(instanceID string) []domain.Order {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Order
	for _, o := range m.orders {
		if o.InstanceID == instanceID {
			out = append(out, *o)
		}
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].CreatedAt.After(out[i].CreatedAt) {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func (m *Memory) Transition(instanceID, id string, from, to domain.OrderState, mutate func(*domain.Order)) bool {
	if !domain.CanTransition(from, to) {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	o, ok := m.orders[key(instanceID, id)]
	if !ok || o.State != from {
		return false
	}
	o.State = to
	o.UpdatedAt = time.Now()
	if mutate != nil {
		mutate(o)
	}
	return true
}

func (m *Memory) CountOrdersSince(instanceID string, buyerID int64, since time.Time) (shop, buyer int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.orders {
		if o.InstanceID != instanceID || o.CreatedAt.Before(since) {
			continue
		}
		if o.State == domain.StateCancelledExpired {
			continue
		}
		shop++
		if o.BuyerID == buyerID {
			buyer++
		}
	}
	return
}
