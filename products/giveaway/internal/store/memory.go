package store

import (
	"sort"
	"sync"

	"github.com/mrjvadi/products/giveaway/internal/domain"
)

// Memory پیاده‌سازی حافظه‌ای Store برای اجرا و تست محلی است. منبع حقیقت در
// استقرار Postgres با RLS است (migrations/schema.sql)؛ قرارداد یکی است و
// جداسازی instance در هر دو اعمال می‌شود. همه خواندن‌ها کپی برمی‌گردانند تا
// صدا‌زننده نتواند رکورد مشتری دیگر (یا همان مشتری) را بی‌صدا عوض کند.
type Memory struct {
	mu           sync.Mutex
	instances    map[string]*domain.Instance
	campaigns    map[string]*domain.Campaign    // کلید: instance|campaign
	participants map[string]*domain.Participant // کلید: instance|campaign|telegram
	points       map[string]*domain.PointEvent  // کلید: id
	draws        map[string]*domain.DrawResult  // کلید: instance|campaign
	claims       map[string]*domain.Claim       // کلید: instance|campaign|rank|telegram
	flags        map[string]*domain.FraudFlag   // کلید: id
	audit        []*domain.AuditEntry
}

func NewMemory() *Memory {
	return &Memory{
		instances:    map[string]*domain.Instance{},
		campaigns:    map[string]*domain.Campaign{},
		participants: map[string]*domain.Participant{},
		points:       map[string]*domain.PointEvent{},
		draws:        map[string]*domain.DrawResult{},
		claims:       map[string]*domain.Claim{},
		flags:        map[string]*domain.FraudFlag{},
	}
}

func key(parts ...string) string {
	s := ""
	for i, p := range parts {
		if i > 0 {
			s += "|"
		}
		s += p
	}
	return s
}

func cp[T any](v *T) *T { c := *v; return &c }

func (m *Memory) PutInstance(in *domain.Instance) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.instances[in.ID] = cp(in)
	return nil
}

func (m *Memory) Instance(id string) (*domain.Instance, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	in, ok := m.instances[id]
	if !ok {
		return nil, ErrNotFound
	}
	return cp(in), nil
}

func (m *Memory) PutCampaign(c *domain.Campaign) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.campaigns[key(c.InstanceID, c.ID)] = cp(c)
	return nil
}

func (m *Memory) Campaign(instanceID, campaignID string) (*domain.Campaign, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.campaigns[key(instanceID, campaignID)]
	if !ok {
		return nil, ErrNotFound
	}
	return cp(c), nil
}

func (m *Memory) Campaigns(instanceID string) []*domain.Campaign {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*domain.Campaign
	for _, c := range m.campaigns {
		if c.InstanceID == instanceID {
			out = append(out, cp(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (m *Memory) AllActiveCampaigns() []*domain.Campaign {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*domain.Campaign
	for _, c := range m.campaigns {
		if c.Status == domain.StatusActive || c.Status == domain.StatusDrawn {
			out = append(out, cp(c))
		}
	}
	return out
}

func (m *Memory) PutParticipant(p *domain.Participant) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := key(p.InstanceID, p.CampaignID, itoa(p.TelegramID))
	if _, ok := m.participants[k]; ok {
		// به‌روزرسانی همان شرکت‌کننده مجاز است؛ ساخت تکراری را سرویس جلویش را می‌گیرد.
		m.participants[k] = cp(p)
		return nil
	}
	m.participants[k] = cp(p)
	return nil
}

func (m *Memory) Participant(instanceID, campaignID string, telegramID int64) (*domain.Participant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.participants[key(instanceID, campaignID, itoa(telegramID))]
	if !ok {
		return nil, ErrNotFound
	}
	return cp(p), nil
}

func (m *Memory) ParticipantByCode(instanceID, campaignID, code string) (*domain.Participant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.participants {
		if p.InstanceID == instanceID && p.CampaignID == campaignID && p.InviteCode == code {
			return cp(p), nil
		}
	}
	return nil, ErrNotFound
}

func (m *Memory) Participants(instanceID, campaignID string) []*domain.Participant {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*domain.Participant
	for _, p := range m.participants {
		if p.InstanceID == instanceID && p.CampaignID == campaignID {
			out = append(out, cp(p))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JoinedAt.Before(out[j].JoinedAt) })
	return out
}

func (m *Memory) AppendPoint(e *domain.PointEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.points[e.ID]; ok {
		return ErrExists
	}
	m.points[e.ID] = cp(e)
	return nil
}

func (m *Memory) UpdatePoint(e *domain.PointEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.points[e.ID]
	if !ok || old.InstanceID != e.InstanceID {
		return ErrNotFound
	}
	m.points[e.ID] = cp(e)
	return nil
}

func (m *Memory) Points(instanceID, campaignID string) []*domain.PointEvent {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*domain.PointEvent
	for _, e := range m.points {
		if e.InstanceID == instanceID && e.CampaignID == campaignID {
			out = append(out, cp(e))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (m *Memory) PutDraw(d *domain.DrawResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.draws[key(d.InstanceID, d.CampaignID)] = cp(d)
	return nil
}

func (m *Memory) Draw(instanceID, campaignID string) (*domain.DrawResult, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.draws[key(instanceID, campaignID)]
	if !ok {
		return nil, ErrNotFound
	}
	return cp(d), nil
}

func (m *Memory) PutClaim(c *domain.Claim) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.claims[key(c.InstanceID, c.CampaignID, itoa(int64(c.Rank)), itoa(c.TelegramID))] = cp(c)
	return nil
}

func (m *Memory) Claims(instanceID, campaignID string) []*domain.Claim {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*domain.Claim
	for _, c := range m.claims {
		if c.InstanceID == instanceID && c.CampaignID == campaignID {
			out = append(out, cp(c))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rank < out[j].Rank })
	return out
}

func (m *Memory) AppendFlag(f *domain.FraudFlag) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.flags[f.ID] = cp(f)
	return nil
}

func (m *Memory) UpdateFlag(f *domain.FraudFlag) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	old, ok := m.flags[f.ID]
	if !ok || old.InstanceID != f.InstanceID {
		return ErrNotFound
	}
	m.flags[f.ID] = cp(f)
	return nil
}

func (m *Memory) Flags(instanceID, campaignID string) []*domain.FraudFlag {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*domain.FraudFlag
	for _, f := range m.flags {
		if f.InstanceID == instanceID && (campaignID == "" || f.CampaignID == campaignID) {
			out = append(out, cp(f))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

func (m *Memory) AppendAudit(a *domain.AuditEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audit = append(m.audit, cp(a))
}

func (m *Memory) Audit(instanceID string) []*domain.AuditEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []*domain.AuditEntry
	for _, a := range m.audit {
		if a.InstanceID == instanceID {
			out = append(out, cp(a))
		}
	}
	return out
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var b [20]byte
	i := len(b)
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
