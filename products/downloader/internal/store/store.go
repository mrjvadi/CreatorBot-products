// Package store is the product's data layer. Every record is keyed by
// instance_id first: cross-instance reads are impossible by construction
// here, and in production the same tables sit behind Postgres row-level
// security (the kit pattern) so a forgotten WHERE cannot leak between
// customers. This v1 keeps data in memory for local runs/tests; the
// method set is the contract a Postgres implementation must satisfy.
//
// No money is stored here — only access rights (subscriptions), settings,
// blocklists, takedown requests and counters. Balances live in botpay.
package store

import (
	"sort"
	"sync"
	"time"

	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/i18n"
)

// Settings are the owner's grouped bot settings (one model for bot+panel).
type Settings struct {
	// Group: appearance & texts
	WelcomeText string
	CaptionTpl  string
	// Group: access & ads
	ForceJoin  bool
	AdsEnabled bool // only honoured on paid instance plans
	// Group: limits
	MaxFileMB int
}

// DefaultSettings are sensible out of the box.
func DefaultSettings() Settings {
	return Settings{ForceJoin: true, AdsEnabled: true, MaxFileMB: 100,
		CaptionTpl: "{owner}\n{source}"}
}

// User is one end-user of one instance.
type User struct {
	InstanceID string
	UserID     int64
	Lang       i18n.Lang
	Blocked    bool
	Downloads  int
	FirstSeen  time.Time
	LastSeen   time.Time
}

// HistoryItem is a delivered download (shortcode only — links are not a
// CRM asset; retention is short and per instance).
type HistoryItem struct {
	Shortcode string
	Owner     string
	At        time.Time
}

// Takedown is a content-owner removal request.
type Takedown struct {
	ID         string
	InstanceID string // instance that received the report
	Shortcode  string
	ReporterID int64
	At         time.Time
	Resolved   bool
}

// Store is the in-memory implementation.
type Store struct {
	mu       sync.Mutex
	now      func() time.Time
	settings map[string]Settings
	prices   map[string]map[domain.Tier]int64
	users    map[string]*User // instance\x00user
	subs     map[string]domain.Subscription
	history  map[string][]HistoryItem
	blocked  map[string]bool // instance\x00shortcode-or-owner
	takedown []Takedown
	globally map[string]bool // shortcode removed platform-wide
	menus    map[string]string
	seq      int
}

// New builds an empty store.
func New() *Store {
	return &Store{now: time.Now, settings: map[string]Settings{},
		prices: map[string]map[domain.Tier]int64{}, users: map[string]*User{},
		subs: map[string]domain.Subscription{}, history: map[string][]HistoryItem{},
		blocked: map[string]bool{}, globally: map[string]bool{},
		menus: map[string]string{}}
}

func ukey(instance string, user int64) string {
	return instance + "\x00" + itoa(user)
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

// Settings returns the instance settings (defaults if unset).
func (s *Store) Settings(instance string) Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v, ok := s.settings[instance]; ok {
		return v
	}
	return DefaultSettings()
}

// SaveSettings replaces the instance settings.
func (s *Store) SaveSettings(instance string, v Settings) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings[instance] = v
}

// Prices returns the instance's monthly tier prices (milli-TON).
func (s *Store) Prices(instance string) []domain.PlanPrice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := domain.DefaultPrices()
	if m, ok := s.prices[instance]; ok {
		for i := range out {
			if v, ok := m[out[i].Tier]; ok {
				out[i].MonthlyMilli = v
			}
		}
	}
	return out
}

// Price returns one tier's monthly price for the instance. The server
// always reads the price from here — never from callback data.
func (s *Store) Price(instance string, tier domain.Tier) (int64, bool) {
	for _, p := range s.Prices(instance) {
		if p.Tier == tier {
			return p.MonthlyMilli, true
		}
	}
	return 0, false
}

// SetPrice updates a tier price (panel, owner only).
func (s *Store) SetPrice(instance string, tier domain.Tier, milli int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prices[instance] == nil {
		s.prices[instance] = map[domain.Tier]int64{}
	}
	s.prices[instance][tier] = milli
}

// TouchUser registers/refreshes a user of this instance.
func (s *Store) TouchUser(instance string, userID int64, lang i18n.Lang) User {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := ukey(instance, userID)
	u, ok := s.users[k]
	if !ok {
		u = &User{InstanceID: instance, UserID: userID, Lang: lang,
			FirstSeen: s.now()}
		s.users[k] = u
	}
	u.LastSeen = s.now()
	return *u
}

// SetLang stores the user's language (per instance).
func (s *Store) SetLang(instance string, userID int64, lang i18n.Lang) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.users[ukey(instance, userID)]; ok {
		u.Lang = lang
	}
}

// Lang returns the user's language, defaulting to fa.
func (s *Store) Lang(instance string, userID int64) i18n.Lang {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.users[ukey(instance, userID)]; ok && u.Lang != "" {
		return u.Lang
	}
	return i18n.FA
}

// Users lists only this instance's users (panel).
func (s *Store) Users(instance string) []User {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []User
	for _, u := range s.users {
		if u.InstanceID == instance {
			out = append(out, *u)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].LastSeen.After(out[j].LastSeen) })
	return out
}

// BlockUser / IsUserBlocked: per-instance user blocklist.
func (s *Store) BlockUser(instance string, userID int64, blocked bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.users[ukey(instance, userID)]; ok {
		u.Blocked = blocked
	}
}
func (s *Store) IsUserBlocked(instance string, userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	u, ok := s.users[ukey(instance, userID)]
	return ok && u.Blocked
}

// GrantSubscription records an access right after a confirmed payment.
// Extends from the later of now / current expiry.
func (s *Store) GrantSubscription(instance string, userID int64, tier domain.Tier, months int) domain.Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := ukey(instance, userID)
	base := s.now()
	if cur, ok := s.subs[k]; ok && cur.ExpiresAt.After(base) && cur.Tier == tier {
		base = cur.ExpiresAt
	}
	sub := domain.Subscription{InstanceID: instance, UserID: userID, Tier: tier,
		ExpiresAt: base.AddDate(0, months, 0)}
	s.subs[k] = sub
	return sub
}

// TierOf returns the user's effective tier in this instance (fail-closed
// to free when expired/absent).
func (s *Store) TierOf(instance string, userID int64) domain.Tier {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sub, ok := s.subs[ukey(instance, userID)]; ok && sub.Active(s.now()) {
		return sub.Tier
	}
	return domain.TierFree
}

// Subscription returns the raw subscription, if any.
func (s *Store) Subscription(instance string, userID int64) (domain.Subscription, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.subs[ukey(instance, userID)]
	return v, ok
}

// ActiveSubscriptions counts paid users of the instance.
func (s *Store) ActiveSubscriptions(instance string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, sub := range s.subs {
		if sub.InstanceID == instance && sub.Active(s.now()) {
			n++
		}
	}
	return n
}

// RecordDownload appends history + counters for this instance/user.
func (s *Store) RecordDownload(instance string, userID int64, item HistoryItem) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := ukey(instance, userID)
	s.history[k] = append([]HistoryItem{item}, s.history[k]...)
	if len(s.history[k]) > 50 {
		s.history[k] = s.history[k][:50]
	}
	if u, ok := s.users[k]; ok {
		u.Downloads++
	}
}

// History returns the user's recent downloads in this instance.
func (s *Store) History(instance string, userID int64) []HistoryItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.history[ukey(instance, userID)]
	out := make([]HistoryItem, len(src))
	copy(out, src)
	return out
}

// BlockContent blocks a shortcode or owner handle inside one instance.
func (s *Store) BlockContent(instance, target string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.blocked[instance+"\x00"+target] = true
}

// IsContentBlocked checks instance blocklist + platform-wide takedown.
func (s *Store) IsContentBlocked(instance, shortcode, owner string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.globally[shortcode] ||
		s.blocked[instance+"\x00"+shortcode] ||
		(owner != "" && s.blocked[instance+"\x00"+owner])
}

// AddTakedown records a removal request and returns it.
func (s *Store) AddTakedown(instance, shortcode string, reporter int64) Takedown {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	t := Takedown{ID: "td-" + itoa(int64(s.seq)), InstanceID: instance,
		Shortcode: shortcode, ReporterID: reporter, At: s.now()}
	s.takedown = append(s.takedown, t)
	return t
}

// Takedowns lists requests received by this instance.
func (s *Store) Takedowns(instance string) []Takedown {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Takedown
	for _, t := range s.takedown {
		if t.InstanceID == instance {
			out = append(out, t)
		}
	}
	return out
}

// ResolveTakedownGlobally removes a shortcode platform-wide (platform
// admin action): every instance stops delivering it.
func (s *Store) ResolveTakedownGlobally(shortcode string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.globally[shortcode] = true
	for i := range s.takedown {
		if s.takedown[i].Shortcode == shortcode {
			s.takedown[i].Resolved = true
		}
	}
}

// SetMenuNonce / MenuNonce: the latest menu nonce per instance+user+chat.
// Callbacks carrying any other nonce are stale or forged and rejected.
func (s *Store) SetMenuNonce(instance string, userID, chatID int64, nonce string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.menus[instance+"\x00"+itoa(userID)+"\x00"+itoa(chatID)] = nonce
}
func (s *Store) MenuNonce(instance string, userID, chatID int64) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.menus[instance+"\x00"+itoa(userID)+"\x00"+itoa(chatID)]
}
