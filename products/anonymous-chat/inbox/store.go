package inbox

import (
	"sort"
	"sync"
)

// Store is the persistence boundary. Every method takes the instance id
// first and must scope its query by it — in the Mongo implementation that
// means instance_id is the leading key of every compound index and appears
// in every filter (design §6.1). There is intentionally no method that can
// look anything up across instances.
//
// The host product supplies the production implementation (Mongo, alongside
// its other collections); MemoryStore below is for tests and the demo.
type Store interface {
	GetSettings(inst InstanceID) (*Settings, error)
	PutSettings(s *Settings) error

	GetThread(inst InstanceID, code string) (*Thread, error)
	PutThread(t *Thread) error
	DeleteThread(inst InstanceID, code string) error
	ListThreads(inst InstanceID) ([]*Thread, error)

	PutBlock(b *Block) error
	DeleteBlock(inst InstanceID, by Role, senderHash string) error
	ListBlocks(inst InstanceID) ([]*Block, error)

	PutReport(r *Report) error
	GetReport(inst InstanceID, id string) (*Report, error)
	ListReports(inst InstanceID) ([]*Report, error)
}

// MemoryStore is a bounded in-process Store. Caps keep a hostile instance
// from growing memory without limit (resource ceiling, design checklist).
type MemoryStore struct {
	mu       sync.Mutex
	settings map[InstanceID]*Settings
	threads  map[string]*Thread // instance|code
	blocks   map[string]*Block  // instance|by|senderHash
	reports  map[string]*Report // instance|id

	MaxThreadsPerInstance int // default 10000
	MaxReportsPerInstance int // default 5000
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		settings:              map[InstanceID]*Settings{},
		threads:               map[string]*Thread{},
		blocks:                map[string]*Block{},
		reports:               map[string]*Report{},
		MaxThreadsPerInstance: 10000,
		MaxReportsPerInstance: 5000,
	}
}

func key(parts ...string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "|"
		}
		out += p
	}
	return out
}

func cloneSettings(s *Settings) *Settings {
	if s == nil {
		return nil
	}
	c := *s
	c.Welcome = cloneMap(s.Welcome)
	c.AutoReply = cloneMap(s.AutoReply)
	c.BlockedWords = append([]string(nil), s.BlockedWords...)
	return &c
}

func cloneMap(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	c := make(map[string]string, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

func cloneThread(t *Thread) *Thread {
	if t == nil {
		return nil
	}
	c := *t
	c.ring = append([]ringMsg(nil), t.ring...)
	return &c
}

func (m *MemoryStore) GetSettings(inst InstanceID) (*Settings, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.settings[inst]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneSettings(s), nil
}

func (m *MemoryStore) PutSettings(s *Settings) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[s.InstanceID] = cloneSettings(s)
	return nil
}

func (m *MemoryStore) GetThread(inst InstanceID, code string) (*Thread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.threads[key(string(inst), code)]
	if !ok {
		return nil, ErrNotFound
	}
	return cloneThread(t), nil
}

func (m *MemoryStore) PutThread(t *Thread) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(string(t.InstanceID), t.Code)
	if _, exists := m.threads[k]; !exists {
		n := 0
		for _, x := range m.threads {
			if x.InstanceID == t.InstanceID {
				n++
			}
		}
		if n >= m.MaxThreadsPerInstance {
			return ErrQuota
		}
	}
	m.threads[k] = cloneThread(t)
	return nil
}

func (m *MemoryStore) DeleteThread(inst InstanceID, code string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.threads, key(string(inst), code))
	return nil
}

func (m *MemoryStore) ListThreads(inst InstanceID) ([]*Thread, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Thread
	for _, t := range m.threads {
		if t.InstanceID == inst {
			out = append(out, cloneThread(t))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastAt.After(out[j].LastAt) })
	return out, nil
}

func (m *MemoryStore) PutBlock(b *Block) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := *b
	m.blocks[key(string(b.InstanceID), string(b.By), b.senderHash)] = &c
	return nil
}

func (m *MemoryStore) DeleteBlock(inst InstanceID, by Role, senderHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.blocks, key(string(inst), string(by), senderHash))
	return nil
}

func (m *MemoryStore) ListBlocks(inst InstanceID) ([]*Block, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Block
	for _, b := range m.blocks {
		if b.InstanceID == inst {
			c := *b
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.After(out[j].At) })
	return out, nil
}

func (m *MemoryStore) PutReport(r *Report) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(string(r.InstanceID), r.ID)
	if _, exists := m.reports[k]; !exists {
		n := 0
		for _, x := range m.reports {
			if x.InstanceID == r.InstanceID {
				n++
			}
		}
		if n >= m.MaxReportsPerInstance {
			return ErrQuota
		}
	}
	c := *r
	c.snapshotEnc = append([]byte(nil), r.snapshotEnc...)
	m.reports[k] = &c
	return nil
}

func (m *MemoryStore) GetReport(inst InstanceID, id string) (*Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.reports[key(string(inst), id)]
	if !ok {
		return nil, ErrNotFound
	}
	c := *r
	c.snapshotEnc = append([]byte(nil), r.snapshotEnc...)
	return &c, nil
}

func (m *MemoryStore) ListReports(inst InstanceID) ([]*Report, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*Report
	for _, r := range m.reports {
		if r.InstanceID == inst {
			c := *r
			c.snapshotEnc = append([]byte(nil), r.snapshotEnc...)
			out = append(out, &c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out, nil
}
