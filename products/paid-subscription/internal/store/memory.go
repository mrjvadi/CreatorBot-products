// Package store is the instance-scoped data layer. The in-memory
// implementation is for local runs/tests; production swaps in Postgres
// with instance_id + RLS behind the same interface. Every method takes
// instanceID first and refuses cross-instance access by construction:
// records are keyed and filtered by it, never by id alone.
package store

import (
	"errors"
	"sync"

	"github.com/mrjvadi/products/paid-subscription/internal/domain"
)

var ErrNotFound = errors.New("store: not found")

type Store interface {
	PutInstance(domain.Instance)
	Instance(id string) (domain.Instance, error)

	PutChannel(domain.Channel)
	Channel(instanceID, id string) (domain.Channel, error)
	Channels(instanceID string) []domain.Channel

	PutPlan(domain.Plan)
	Plan(instanceID, id string) (domain.Plan, error)
	Plans(instanceID, channelID string) []domain.Plan

	PutDiscount(domain.Discount)
	Discount(instanceID, code string) (domain.Discount, error)

	PutOrder(domain.Order)
	Order(instanceID, id string) (domain.Order, error)
	OrderByIdempotency(instanceID, key string) (domain.Order, error)
	Orders(instanceID string) []domain.Order

	PutSub(domain.Subscription)
	Sub(instanceID, id string) (domain.Subscription, error)
	SubByUserChannel(instanceID string, userID int64, channelID string) (domain.Subscription, error)
	Subs(instanceID string) []domain.Subscription
	AllSubs() []domain.Subscription // sweep only; still instance-tagged per row

	TrialClaimed(instanceID string, userID int64, channelID string) bool
	ClaimTrial(instanceID string, userID int64, channelID string)

	PutGrant(domain.InviteGrant)
	Grant(instanceID, id string) (domain.InviteGrant, error)
	Grants(instanceID string) []domain.InviteGrant

	PutReminder(domain.Reminder) bool // false if key already exists (dedupe)
	Reminders(instanceID string) []domain.Reminder

	Audit(domain.Audit)
	Audits(instanceID string) []domain.Audit
}

type Memory struct {
	mu        sync.Mutex
	instances map[string]domain.Instance
	channels  map[string]domain.Channel
	plans     map[string]domain.Plan
	discounts map[string]domain.Discount
	orders    map[string]domain.Order
	subs      map[string]domain.Subscription
	trials    map[string]bool
	grants    map[string]domain.InviteGrant
	reminders map[string]domain.Reminder
	audits    []domain.Audit
}

func NewMemory() *Memory {
	return &Memory{
		instances: map[string]domain.Instance{}, channels: map[string]domain.Channel{},
		plans: map[string]domain.Plan{}, discounts: map[string]domain.Discount{},
		orders: map[string]domain.Order{}, subs: map[string]domain.Subscription{},
		trials: map[string]bool{}, grants: map[string]domain.InviteGrant{},
		reminders: map[string]domain.Reminder{},
	}
}

func key(instance, id string) string { return instance + "\x00" + id }

func (m *Memory) PutInstance(v domain.Instance) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.instances[v.ID] = v
}
func (m *Memory) Instance(id string) (domain.Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.instances[id]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *Memory) PutChannel(v domain.Channel) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.channels[key(v.InstanceID, v.ID)] = v
}
func (m *Memory) Channel(i, id string) (domain.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.channels[key(i, id)]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *Memory) Channels(i string) []domain.Channel {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Channel
	for _, v := range m.channels {
		if v.InstanceID == i {
			out = append(out, v)
		}
	}
	return out
}
func (m *Memory) PutPlan(v domain.Plan) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.plans[key(v.InstanceID, v.ID)] = v
}
func (m *Memory) Plan(i, id string) (domain.Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.plans[key(i, id)]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *Memory) Plans(i, ch string) []domain.Plan {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Plan
	for _, v := range m.plans {
		if v.InstanceID == i && (ch == "" || v.ChannelID == ch) {
			out = append(out, v)
		}
	}
	return out
}
func (m *Memory) PutDiscount(v domain.Discount) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.discounts[key(v.InstanceID, v.Code)] = v
}
func (m *Memory) Discount(i, code string) (domain.Discount, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.discounts[key(i, code)]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *Memory) PutOrder(v domain.Order) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.orders[key(v.InstanceID, v.ID)] = v
}
func (m *Memory) Order(i, id string) (domain.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.orders[key(i, id)]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *Memory) OrderByIdempotency(i, k string) (domain.Order, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.orders {
		if v.InstanceID == i && v.Idempotency == k {
			return v, nil
		}
	}
	return domain.Order{}, ErrNotFound
}
func (m *Memory) Orders(i string) []domain.Order {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Order
	for _, v := range m.orders {
		if v.InstanceID == i {
			out = append(out, v)
		}
	}
	return out
}
func (m *Memory) PutSub(v domain.Subscription) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.subs[key(v.InstanceID, v.ID)] = v
}
func (m *Memory) Sub(i, id string) (domain.Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.subs[key(i, id)]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *Memory) SubByUserChannel(i string, u int64, ch string) (domain.Subscription, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, v := range m.subs {
		if v.InstanceID == i && v.UserID == u && v.ChannelID == ch {
			return v, nil
		}
	}
	return domain.Subscription{}, ErrNotFound
}
func (m *Memory) Subs(i string) []domain.Subscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Subscription
	for _, v := range m.subs {
		if v.InstanceID == i {
			out = append(out, v)
		}
	}
	return out
}
func (m *Memory) AllSubs() []domain.Subscription {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Subscription
	for _, v := range m.subs {
		out = append(out, v)
	}
	return out
}
func trialKey(i string, u int64, ch string) string {
	return i + "\x00" + ch + "\x00" + itoa(u)
}
func itoa(u int64) string {
	if u == 0 {
		return "0"
	}
	neg := u < 0
	if neg {
		u = -u
	}
	var b []byte
	for u > 0 {
		b = append([]byte{byte('0' + u%10)}, b...)
		u /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}
func (m *Memory) TrialClaimed(i string, u int64, ch string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.trials[trialKey(i, u, ch)]
}
func (m *Memory) ClaimTrial(i string, u int64, ch string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.trials[trialKey(i, u, ch)] = true
}
func (m *Memory) PutGrant(v domain.InviteGrant) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.grants[key(v.InstanceID, v.ID)] = v
}
func (m *Memory) Grant(i, id string) (domain.InviteGrant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.grants[key(i, id)]
	if !ok {
		return v, ErrNotFound
	}
	return v, nil
}
func (m *Memory) Grants(i string) []domain.InviteGrant {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.InviteGrant
	for _, v := range m.grants {
		if v.InstanceID == i {
			out = append(out, v)
		}
	}
	return out
}
func (m *Memory) PutReminder(v domain.Reminder) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.reminders[v.Key]; ok {
		return false
	}
	m.reminders[v.Key] = v
	return true
}
func (m *Memory) Reminders(i string) []domain.Reminder {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Reminder
	for _, v := range m.reminders {
		if v.InstanceID == i {
			out = append(out, v)
		}
	}
	return out
}
func (m *Memory) Audit(v domain.Audit) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audits = append(m.audits, v)
}
func (m *Memory) Audits(i string) []domain.Audit {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Audit
	for _, v := range m.audits {
		if v.InstanceID == i {
			out = append(out, v)
		}
	}
	return out
}
