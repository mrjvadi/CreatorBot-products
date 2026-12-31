package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// Memory is a concurrency-safe in-memory Store. Data is partitioned by
// instanceID at the top level, so a cross-instance read is structurally
// impossible, mirroring RLS. An optional JSON snapshot file gives local
// durability across restarts.
type Memory struct {
	mu       sync.Mutex
	path     string
	byInst   map[string]*instanceData
	counters map[string]int64
}

type instanceData struct {
	Channels     map[string]domain.Channel      `json:"channels"`
	Contents     map[string]domain.Content      `json:"contents"`
	Templates    map[string]domain.Template     `json:"templates"`
	Publications map[string]domain.Publication  `json:"publications"`
	Deliveries   map[string]domain.Delivery     `json:"deliveries"`
	Recurrences  map[string]domain.Recurrence   `json:"recurrences"`
	Admins       map[int64]domain.Admin         `json:"admins"`
	Settings     *domain.Settings               `json:"settings,omitempty"`
	Ads          map[string]domain.AdPlacement  `json:"ads"`
	Inbox        map[string]domain.InboxMessage `json:"inbox"`
	// SenderHash is json:"-" on the domain type, so hashes are kept in a
	// parallel map for snapshot durability without ever being serialised
	// through the API surface.
	InboxHashes map[string]string   `json:"inbox_hashes"`
	Routes      map[string]int64    `json:"routes"`
	Blocked     map[string]bool     `json:"blocked"`
	Clicks      []domain.Click      `json:"clicks"`
	AuditLog    []domain.AuditEntry `json:"audit"`
}

func newInstanceData() *instanceData {
	return &instanceData{
		Channels: map[string]domain.Channel{}, Contents: map[string]domain.Content{},
		Templates: map[string]domain.Template{}, Publications: map[string]domain.Publication{},
		Deliveries: map[string]domain.Delivery{}, Recurrences: map[string]domain.Recurrence{},
		Admins: map[int64]domain.Admin{}, Ads: map[string]domain.AdPlacement{},
		Inbox: map[string]domain.InboxMessage{}, InboxHashes: map[string]string{},
		Routes: map[string]int64{}, Blocked: map[string]bool{},
	}
}

// NewMemory returns an empty store. If path is non-empty, a snapshot is
// loaded when present and rewritten (atomically) after every mutation.
func NewMemory(path string) (*Memory, error) {
	m := &Memory{path: path, byInst: map[string]*instanceData{}, counters: map[string]int64{}}
	if path == "" {
		return m, nil
	}
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var snap struct {
		ByInst   map[string]*instanceData `json:"by_inst"`
		Counters map[string]int64         `json:"counters"`
	}
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("store: corrupt snapshot: %w", err) // fail closed
	}
	m.byInst, m.counters = snap.ByInst, snap.Counters
	for _, d := range m.byInst {
		for id, msg := range d.Inbox {
			msg.SenderHash = d.InboxHashes[id]
			d.Inbox[id] = msg
		}
	}
	return m, nil
}

func (m *Memory) inst(id string) *instanceData {
	d, ok := m.byInst[id]
	if !ok {
		d = newInstanceData()
		m.byInst[id] = d
	}
	return d
}

func (m *Memory) saveLocked() {
	if m.path == "" {
		return
	}
	raw, err := json.Marshal(struct {
		ByInst   map[string]*instanceData `json:"by_inst"`
		Counters map[string]int64         `json:"counters"`
	}{m.byInst, m.counters})
	if err != nil {
		return
	}
	tmp := filepath.Join(filepath.Dir(m.path), ".snapshot.tmp")
	if os.WriteFile(tmp, raw, 0o600) == nil {
		_ = os.Rename(tmp, m.path)
	}
}

// NextID implements Store.
func (m *Memory) NextID(instanceID, prefix string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := instanceID + "/" + prefix
	m.counters[key]++
	m.saveLocked()
	return fmt.Sprintf("%s_%d", prefix, m.counters[key])
}

func (m *Memory) PutChannel(c domain.Channel) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(c.InstanceID).Channels[c.ID] = c
	m.saveLocked()
	return nil
}
func (m *Memory) Channel(instanceID, id string) (domain.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.inst(instanceID).Channels[id]
	if !ok {
		return domain.Channel{}, ErrNotFound
	}
	return c, nil
}
func (m *Memory) ChannelByChat(instanceID string, chatID int64) (domain.Channel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.inst(instanceID).Channels {
		if c.ChatID == chatID {
			return c, nil
		}
	}
	return domain.Channel{}, ErrNotFound
}
func (m *Memory) Channels(instanceID string) []domain.Channel {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := values(m.inst(instanceID).Channels)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}
func (m *Memory) DeleteChannel(instanceID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(instanceID)
	if _, ok := d.Channels[id]; !ok {
		return ErrNotFound
	}
	delete(d.Channels, id)
	m.saveLocked()
	return nil
}

func (m *Memory) PutContent(c domain.Content) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(c.InstanceID).Contents[c.ID] = c
	m.saveLocked()
	return nil
}
func (m *Memory) Content(instanceID, id string) (domain.Content, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.inst(instanceID).Contents[id]
	if !ok {
		return domain.Content{}, ErrNotFound
	}
	return c, nil
}
func (m *Memory) PutTemplate(t domain.Template) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(t.InstanceID).Templates[t.ID] = t
	m.saveLocked()
	return nil
}
func (m *Memory) Template(instanceID, id string) (domain.Template, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.inst(instanceID).Templates[id]
	if !ok {
		return domain.Template{}, ErrNotFound
	}
	return t, nil
}
func (m *Memory) Templates(instanceID string) []domain.Template {
	m.mu.Lock()
	defer m.mu.Unlock()
	return values(m.inst(instanceID).Templates)
}
func (m *Memory) DeleteTemplate(instanceID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(instanceID)
	if _, ok := d.Templates[id]; !ok {
		return ErrNotFound
	}
	delete(d.Templates, id)
	m.saveLocked()
	return nil
}

func (m *Memory) PutPublication(p domain.Publication) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(p.InstanceID).Publications[p.ID] = p
	m.saveLocked()
	return nil
}
func (m *Memory) Publication(instanceID, id string) (domain.Publication, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.inst(instanceID).Publications[id]
	if !ok {
		return domain.Publication{}, ErrNotFound
	}
	return p, nil
}
func (m *Memory) PublicationByIdempotency(instanceID, key string) (domain.Publication, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.inst(instanceID).Publications {
		if p.IdempotencyKey == key {
			return p, nil
		}
	}
	return domain.Publication{}, ErrNotFound
}
func (m *Memory) Publications(instanceID string) []domain.Publication {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := values(m.inst(instanceID).Publications)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}
func (m *Memory) PutDelivery(d domain.Delivery) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(d.InstanceID).Deliveries[d.ID] = d
	m.saveLocked()
	return nil
}
func (m *Memory) Delivery(instanceID, id string) (domain.Delivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.inst(instanceID).Deliveries[id]
	if !ok {
		return domain.Delivery{}, ErrNotFound
	}
	return d, nil
}
func (m *Memory) DeliveriesOf(instanceID, publicationID string) []domain.Delivery {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Delivery
	for _, d := range m.inst(instanceID).Deliveries {
		if d.PublicationID == publicationID {
			out = append(out, d)
		}
	}
	return out
}
func (m *Memory) AllDeliveries(instanceID string) []domain.Delivery {
	m.mu.Lock()
	defer m.mu.Unlock()
	return values(m.inst(instanceID).Deliveries)
}
func (m *Memory) ClaimDelivery(instanceID, id string, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(instanceID)
	del, ok := d.Deliveries[id]
	if !ok || del.State != domain.DeliveryPending {
		return false
	}
	if del.RetryAfter != nil && now.Before(*del.RetryAfter) {
		return false
	}
	del.State = domain.DeliveryClaimed
	del.ClaimedAt = &now
	del.Attempts++
	d.Deliveries[id] = del
	m.saveLocked()
	return true
}

func (m *Memory) PutRecurrence(r domain.Recurrence) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(r.InstanceID).Recurrences[r.ID] = r
	m.saveLocked()
	return nil
}
func (m *Memory) Recurrence(instanceID, id string) (domain.Recurrence, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.inst(instanceID).Recurrences[id]
	if !ok {
		return domain.Recurrence{}, ErrNotFound
	}
	return r, nil
}
func (m *Memory) Recurrences(instanceID string) []domain.Recurrence {
	m.mu.Lock()
	defer m.mu.Unlock()
	return values(m.inst(instanceID).Recurrences)
}
func (m *Memory) DeleteRecurrence(instanceID, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(instanceID)
	if _, ok := d.Recurrences[id]; !ok {
		return ErrNotFound
	}
	delete(d.Recurrences, id)
	m.saveLocked()
	return nil
}

func (m *Memory) PutAdmin(a domain.Admin) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(a.InstanceID).Admins[a.TelegramID] = a
	m.saveLocked()
	return nil
}
func (m *Memory) Admin(instanceID string, telegramID int64) (domain.Admin, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.inst(instanceID).Admins[telegramID]
	if !ok {
		return domain.Admin{}, ErrNotFound
	}
	return a, nil
}
func (m *Memory) Admins(instanceID string) []domain.Admin {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]domain.Admin, 0, len(m.inst(instanceID).Admins))
	for _, a := range m.inst(instanceID).Admins {
		out = append(out, a)
	}
	return out
}
func (m *Memory) DeleteAdmin(instanceID string, telegramID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(instanceID)
	if _, ok := d.Admins[telegramID]; !ok {
		return ErrNotFound
	}
	delete(d.Admins, telegramID)
	m.saveLocked()
	return nil
}
func (m *Memory) Settings(instanceID string) (domain.Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.inst(instanceID).Settings
	if s == nil {
		return domain.Settings{}, ErrNotFound
	}
	return *s, nil
}
func (m *Memory) PutSettings(s domain.Settings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(s.InstanceID).Settings = &s
	m.saveLocked()
	return nil
}

func (m *Memory) PutAdPlacement(a domain.AdPlacement) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(a.InstanceID).Ads[a.ID] = a
	m.saveLocked()
	return nil
}
func (m *Memory) AdPlacement(instanceID, id string) (domain.AdPlacement, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	a, ok := m.inst(instanceID).Ads[id]
	if !ok {
		return domain.AdPlacement{}, ErrNotFound
	}
	return a, nil
}
func (m *Memory) AdPlacements(instanceID string) []domain.AdPlacement {
	m.mu.Lock()
	defer m.mu.Unlock()
	return values(m.inst(instanceID).Ads)
}
func (m *Memory) PutInbox(msg domain.InboxMessage) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(msg.InstanceID)
	d.Inbox[msg.ID] = msg
	d.InboxHashes[msg.ID] = msg.SenderHash
	m.saveLocked()
	return nil
}
func (m *Memory) InboxMessage(instanceID, id string) (domain.InboxMessage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	msg, ok := m.inst(instanceID).Inbox[id]
	if !ok {
		return domain.InboxMessage{}, ErrNotFound
	}
	return msg, nil
}
func (m *Memory) Inbox(instanceID string) []domain.InboxMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := values(m.inst(instanceID).Inbox)
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}
func (m *Memory) SetInboxRoute(instanceID, senderHash string, chatID int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(instanceID).Routes[senderHash] = chatID
	m.saveLocked()
}
func (m *Memory) InboxRoute(instanceID, senderHash string) (int64, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.inst(instanceID).Routes[senderHash]
	return c, ok
}
func (m *Memory) BlockSender(instanceID, senderHash string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inst(instanceID).Blocked[senderHash] = true
	m.saveLocked()
}
func (m *Memory) SenderBlocked(instanceID, senderHash string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.inst(instanceID).Blocked[senderHash]
}
func (m *Memory) AddClick(c domain.Click) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(c.InstanceID)
	d.Clicks = append(d.Clicks, c)
	m.saveLocked()
}
func (m *Memory) Clicks(instanceID string, since time.Time) []domain.Click {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []domain.Click
	for _, c := range m.inst(instanceID).Clicks {
		if !c.At.Before(since) {
			out = append(out, c)
		}
	}
	return out
}
func (m *Memory) AddAudit(e domain.AuditEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.inst(e.InstanceID)
	d.AuditLog = append(d.AuditLog, e)
	m.saveLocked()
}
func (m *Memory) Audit(instanceID string) []domain.AuditEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]domain.AuditEntry(nil), m.inst(instanceID).AuditLog...)
}

func values[V any](m map[string]V) []V {
	out := make([]V, 0, len(m))
	for _, v := range m {
		out = append(out, v)
	}
	return out
}
