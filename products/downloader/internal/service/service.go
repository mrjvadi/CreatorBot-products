// Package service is the core download flow of one bot instance:
//
//	link → validate → blocklist → ads/force-join gate (free tier)
//	     → layer-2 file_id cache → layer-1 media cache
//	     → join in-flight job (dedupe) → priority queue → resolver
//	     → cache both layers → deliver to every waiter
//
// Quota is reserved up front and settled at real cost; failures release
// it. Everything is scoped by instance_id. A Service is one instance;
// several Services may share Shared (caches/queue/resolver) the way the
// central resolver is shared in production, without leaking data between
// instances.
package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/mrjvadi/products/downloader/internal/ads"
	"github.com/mrjvadi/products/downloader/internal/bus"
	"github.com/mrjvadi/products/downloader/internal/cache"
	"github.com/mrjvadi/products/downloader/internal/domain"
	"github.com/mrjvadi/products/downloader/internal/linkparse"
	"github.com/mrjvadi/products/downloader/internal/payments"
	"github.com/mrjvadi/products/downloader/internal/queue"
	"github.com/mrjvadi/products/downloader/internal/quota"
	"github.com/mrjvadi/products/downloader/internal/resolver"
	"github.com/mrjvadi/products/downloader/internal/store"
)

// ErrKind classifies failures for i18n mapping. Raw errors never reach
// the user.
type ErrKind string

const (
	KindPrivate   ErrKind = "private"
	KindNotFound  ErrKind = "not_found"
	KindQuota     ErrKind = "quota"
	KindQueueFull ErrKind = "queue_full"
	KindBusy      ErrKind = "busy"
	KindRateLimit ErrKind = "rate_limit"
	KindBlocked   ErrKind = "blocked"
	KindJoinFirst ErrKind = "join_first"
	KindTooLarge  ErrKind = "too_large"
	KindGeneric   ErrKind = "generic"
)

// Error is a classified service failure.
type Error struct {
	Kind     ErrKind
	JoinURLs []string
	Err      error
}

func (e *Error) Error() string { return fmt.Sprintf("%s: %v", e.Kind, e.Err) }

// Shared is the cross-instance infrastructure (central resolver side).
type Shared struct {
	Store    *store.Store
	Quota    *quota.Manager
	Queue    *queue.Queue
	Media    *cache.MediaCache
	FileIDs  *cache.FileIDCache
	Resolver resolver.Resolver
	Bus      bus.Bus

	mu      sync.Mutex
	flights map[string]*flight
}

// NewShared wires shared infrastructure. Bus may be a mock; a nil bus is
// replaced by a discarding mock only in tests that opt in explicitly via
// bus.Mock — production wiring must pass the real NATS bus.
func NewShared(st *store.Store, q *quota.Manager, qu *queue.Queue,
	mc *cache.MediaCache, fc *cache.FileIDCache, r resolver.Resolver, b bus.Bus) *Shared {
	return &Shared{Store: st, Quota: q, Queue: qu, Media: mc, FileIDs: fc,
		Resolver: r, Bus: b, flights: map[string]*flight{}}
}

type waiter struct {
	svc  *Service
	user int64
	tier domain.Tier
	res  *quota.Reservation
	cost int // units committed on success
	done chan Result
}

type flight struct {
	waiters []*waiter
}

// Service is one bot instance.
type Service struct {
	InstanceID string
	Plan       domain.InstancePlan
	Shared     *Shared
	Checkout   payments.Checkout // shared kit/payments interface; nil = fail closed
	Gate       ads.Gate          // ads/force-join; nil = fail closed for free tier

	mu       sync.Mutex
	rate     map[int64][]time.Time
	paidRefs map[string]paidResult
	now      func() time.Time
}

type paidResult struct {
	sub     domain.Subscription
	receipt payments.Receipt
}

// New builds an instance service.
func New(instanceID string, plan domain.InstancePlan, sh *Shared,
	co payments.Checkout, gate ads.Gate) *Service {
	return &Service{InstanceID: instanceID, Plan: plan, Shared: sh,
		Checkout: co, Gate: gate, rate: map[int64][]time.Time{},
		paidRefs: map[string]paidResult{}, now: time.Now}
}

// Result is the final outcome delivered to one waiter.
type Result struct {
	Media  domain.Media
	FileID string // set on layer-2 hit; otherwise the sender uploads Media
	Cached bool
	Err    *Error
}

// Ticket is returned immediately; Done receives exactly one Result.
type Ticket struct {
	Status   domain.JobStatus
	Position int
	Done     <-chan Result
}

// maxFileBytes honours the owner setting with a hard ceiling.
func (s *Service) maxFileBytes() int64 {
	mb := s.Shared.Store.Settings(s.InstanceID).MaxFileMB
	if mb <= 0 || mb > 500 {
		mb = 100
	}
	return int64(mb) << 20
}

// allowRate is a simple per-user sliding window (submit + costly actions).
func (s *Service) allowRate(userID int64, limit int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	cut := now.Add(-time.Minute)
	ts := s.rate[userID][:0]
	for _, t := range s.rate[userID] {
		if t.After(cut) {
			ts = append(ts, t)
		}
	}
	if len(ts) >= limit {
		s.rate[userID] = ts
		return false
	}
	s.rate[userID] = append(ts, now)
	return true
}

// Submit accepts a validated link. Synchronous rejections (quota, gate,
// blocklist, queue full) return *Error; accepted work returns a Ticket.
func (s *Service) Submit(ctx context.Context, userID int64, link linkparse.Link) (*Ticket, error) {
	sh := s.Shared
	if s.InstanceID == "" || userID == 0 || link.Shortcode == "" {
		return nil, &Error{Kind: KindGeneric, Err: errors.New("bad submit")}
	}
	if !s.allowRate(userID, 20) {
		return nil, &Error{Kind: KindRateLimit, Err: errors.New("rate limit")}
	}
	if sh.Store.IsUserBlocked(s.InstanceID, userID) ||
		sh.Store.IsContentBlocked(s.InstanceID, link.Shortcode, "") {
		return nil, &Error{Kind: KindBlocked, Err: errors.New("blocked")}
	}
	tier := sh.Store.TierOf(s.InstanceID, userID)

	// Ads / force-join gate for the free tier. A free instance cannot
	// disable it; a paid instance may, via settings. Unknown = blocked.
	settings := sh.Store.Settings(s.InstanceID)
	if tier == domain.TierFree && (s.Plan.AdsMandatory() || (settings.AdsEnabled && settings.ForceJoin)) {
		if s.Gate == nil {
			return nil, &Error{Kind: KindGeneric, Err: ads.ErrUnavailable}
		}
		allowed, urls, err := s.Gate.Check(ctx, s.InstanceID, userID)
		if err != nil {
			return nil, &Error{Kind: KindGeneric, Err: err} // fail closed
		}
		if !allowed {
			return nil, &Error{Kind: KindJoinFirst, JoinURLs: urls,
				Err: errors.New("force join")}
		}
	}

	key := link.Key()

	// Layer 2: this instance already has a Telegram file_id.
	if fid, ok := sh.FileIDs.Get(s.InstanceID, key); ok {
		if m, ok2 := sh.Media.Get(key); ok2 {
			return s.cacheTicket(userID, tier, Result{Media: m, FileID: fid, Cached: true})
		}
		// file_id without metadata (layer-1 expired): still deliverable,
		// caption falls back to the canonical link.
		m := domain.Media{Source: link.Source, Shortcode: link.Shortcode,
			Kind: domain.MediaVideo, Owner: "", CDNURL: link.Canonical}
		return s.cacheTicket(userID, tier, Result{Media: m, FileID: fid, Cached: true})
	}
	// Layer 1: resolved before (by any instance); no resolver call.
	if m, ok := sh.Media.Get(key); ok {
		if sh.Store.IsContentBlocked(s.InstanceID, m.Shortcode, m.Owner) {
			return nil, &Error{Kind: KindBlocked, Err: errors.New("owner blocked")}
		}
		return s.cacheTicket(userID, tier, Result{Media: m, Cached: true})
	}

	// Dedupe / queue path.
	sh.mu.Lock()
	if f, ok := sh.flights[key]; ok {
		res, err := sh.Quota.ReserveUser(s.InstanceID, userID, tier, quota.CostCache)
		if err != nil {
			sh.mu.Unlock()
			return nil, quotaErr(err)
		}
		w := &waiter{svc: s, user: userID, tier: tier, res: res,
			cost: quota.CostCache, done: make(chan Result, 1)}
		f.waiters = append(f.waiters, w)
		sh.mu.Unlock()
		return &Ticket{Status: domain.JobDuplicate, Done: w.done}, nil
	}

	res, err := sh.Quota.ReserveUser(s.InstanceID, userID, tier, quota.CostFresh)
	if err != nil {
		sh.mu.Unlock()
		return nil, quotaErr(err)
	}
	if err := res.ReserveInstanceResolve(s.Plan); err != nil {
		res.Release()
		sh.mu.Unlock()
		s.publish(bus.SubjectQuotaExceeded, map[string]any{"scope": "instance"})
		return nil, &Error{Kind: KindQuota, Err: err}
	}
	w := &waiter{svc: s, user: userID, tier: tier, res: res,
		cost: quota.CostFresh, done: make(chan Result, 1)}
	f := &flight{waiters: []*waiter{w}}
	sh.flights[key] = f

	task := &queue.Task{
		Key:      key,
		Priority: domain.Limits(tier).Priority,
		Run: func(ctx context.Context) (domain.Media, error) {
			return s.resolve(ctx, link, tier)
		},
	}
	pos, qerr := sh.Queue.Submit(task)
	if qerr != nil {
		delete(sh.flights, key)
		sh.mu.Unlock()
		res.Release()
		return nil, &Error{Kind: KindQueueFull, Err: qerr}
	}
	sh.mu.Unlock()
	s.publish(bus.SubjectJobQueued, map[string]any{"shortcode": link.Shortcode})
	go s.finishFlight(key, f, task)
	return &Ticket{Status: domain.JobQueued, Position: pos, Done: w.done}, nil
}

func (s *Service) cacheTicket(userID int64, tier domain.Tier, r Result) (*Ticket, error) {
	res, err := s.Shared.Quota.ReserveUser(s.InstanceID, userID, tier, quota.CostCache)
	if err != nil {
		return nil, quotaErr(err)
	}
	res.Commit(quota.CostCache)
	s.Shared.Store.RecordDownload(s.InstanceID, userID, store.HistoryItem{
		Shortcode: r.Media.Shortcode, Owner: r.Media.Owner, At: s.now()})
	s.publish(bus.SubjectCacheHit, map[string]any{"shortcode": r.Media.Shortcode})
	done := make(chan Result, 1)
	done <- r
	return &Ticket{Status: domain.JobCacheHit, Done: done}, nil
}

// resolve calls the central resolver and validates its output before it
// can be cached or delivered (size cap, media kind, CDN URL SSRF check).
func (s *Service) resolve(ctx context.Context, link linkparse.Link, tier domain.Tier) (domain.Media, error) {
	if s.Shared.Resolver == nil {
		return domain.Media{}, resolver.ErrTransient // fail closed
	}
	m, err := s.Shared.Resolver.Resolve(ctx, resolver.Request{
		InstanceID: s.InstanceID, Source: link.Source,
		Shortcode: link.Shortcode, Tier: tier,
		IdempotencyKey: s.InstanceID + ":" + link.Key(),
	})
	if err != nil {
		return domain.Media{}, err
	}
	if m.Kind != domain.MediaVideo && m.Kind != domain.MediaPhoto {
		return domain.Media{}, resolver.ErrTransient
	}
	if err := linkparse.ValidateCDNURL(m.CDNURL); err != nil {
		return domain.Media{}, resolver.ErrTransient
	}
	if m.SizeBytes > s.maxFileBytes() {
		return domain.Media{}, errTooLarge
	}
	m.Source, m.Shortcode = link.Source, link.Shortcode
	return m, nil
}

var errTooLarge = errors.New("file too large")

// finishFlight settles every waiter exactly once.
func (s *Service) finishFlight(key string, f *flight, task *queue.Task) {
	out := <-task.Done
	sh := s.Shared
	sh.mu.Lock()
	delete(sh.flights, key)
	waiters := f.waiters
	sh.mu.Unlock()

	if out.Err != nil {
		kind := classify(out.Err)
		for _, w := range waiters {
			w.res.Release() // failure eats no quota
			w.done <- Result{Err: &Error{Kind: kind, Err: out.Err}}
		}
		s.publish(bus.SubjectJobFailed, map[string]any{"kind": string(kind)})
		return
	}
	m := out.Media
	if sh.Store.IsContentBlocked(s.InstanceID, m.Shortcode, m.Owner) {
		for _, w := range waiters {
			w.res.Release()
			w.done <- Result{Err: &Error{Kind: KindBlocked, Err: errors.New("owner blocked")}}
		}
		return
	}
	sh.Media.Put(m)
	for _, w := range waiters {
		w.res.Commit(w.cost)
		sh.Store.RecordDownload(w.svc.InstanceID, w.user, store.HistoryItem{
			Shortcode: m.Shortcode, Owner: m.Owner, At: s.now()})
		w.done <- Result{Media: m, Cached: w.cost == quota.CostCache}
	}
	s.publish(bus.SubjectJobCompleted, map[string]any{"shortcode": m.Shortcode,
		"waiters": len(waiters)})
}

func classify(err error) ErrKind {
	switch {
	case errors.Is(err, resolver.ErrPrivate):
		return KindPrivate
	case errors.Is(err, resolver.ErrNotFound):
		return KindNotFound
	case errors.Is(err, errTooLarge):
		return KindTooLarge
	default:
		return KindGeneric
	}
}

func quotaErr(err error) error {
	if errors.Is(err, quota.ErrConcurrency) {
		return &Error{Kind: KindBusy, Err: err}
	}
	return &Error{Kind: KindQuota, Err: err}
}

// RememberFileID stores the Telegram file_id the sender got from uploading
// the media, under this instance only (layer 2).
func (s *Service) RememberFileID(media domain.Media, fileID string) {
	s.Shared.FileIDs.Put(s.InstanceID, media.Key(), fileID)
}

// BuySubscription charges the wallet through the shared kit/payments
// interface and, only on a confirmed receipt, grants the access right.
// attemptID makes double-taps idempotent end to end. Price and months are
// validated server-side; nothing monetary is stored here.
func (s *Service) BuySubscription(ctx context.Context, userID int64,
	tier domain.Tier, months int, attemptID string) (domain.Subscription, payments.Receipt, error) {
	if tier != domain.TierPro && tier != domain.TierVIP {
		return domain.Subscription{}, payments.Receipt{}, payments.ErrDeclined
	}
	if months < 1 || months > 12 || attemptID == "" || userID == 0 {
		return domain.Subscription{}, payments.Receipt{}, payments.ErrDeclined
	}
	if s.Checkout == nil {
		return domain.Subscription{}, payments.Receipt{}, payments.ErrUnavailable // fail closed
	}
	price, ok := s.Shared.Store.Price(s.InstanceID, tier)
	if !ok || price <= 0 {
		return domain.Subscription{}, payments.Receipt{}, payments.ErrDeclined
	}
	ref := fmt.Sprintf("%s:%d:%s:%d:%s", s.InstanceID, userID, tier, months, attemptID)

	s.mu.Lock()
	if prev, ok := s.paidRefs[ref]; ok {
		s.mu.Unlock()
		return prev.sub, prev.receipt, nil
	}
	s.mu.Unlock()

	receipt, err := s.Checkout.ChargeWallet(ctx, payments.Charge{
		InstanceID: s.InstanceID, UserID: userID,
		Order:          fmt.Sprintf("sub:%s:%d", tier, months),
		AmountMilliTON: price * int64(months),
		Months:         months, Ref: ref,
	})
	if err != nil {
		return domain.Subscription{}, payments.Receipt{}, err
	}
	sub := s.Shared.Store.GrantSubscription(s.InstanceID, userID, tier, months)
	s.mu.Lock()
	s.paidRefs[ref] = paidResult{sub, receipt}
	s.mu.Unlock()
	s.publish(bus.SubjectSubscriptionOn, map[string]any{
		"user_id": userID, "tier": string(tier), "months": months})
	return sub, receipt, nil
}

// Report records a takedown request and notifies platform admin over NATS.
func (s *Service) Report(userID int64, shortcode string) store.Takedown {
	t := s.Shared.Store.AddTakedown(s.InstanceID, shortcode, userID)
	s.publish(bus.SubjectTakedownRequested, map[string]any{
		"shortcode": shortcode, "takedown_id": t.ID})
	return t
}

// TakedownGlobal removes content platform-wide and purges both caches.
func (s *Service) TakedownGlobal(source, shortcode string) {
	s.Shared.Store.ResolveTakedownGlobally(shortcode)
	key := source + ":" + shortcode
	s.Shared.Media.Purge(key)
	s.Shared.FileIDs.PurgeKey(key)
}

// Stats is the panel dashboard snapshot for this instance only.
type Stats struct {
	InstanceID          string
	Plan                domain.InstancePlan
	Users               int
	ActiveSubscriptions int
	Downloads           int
	ResolveUsedToday    int
	ResolveCapToday     int
	QueuePending        int
	QueueRunning        int
	CacheEntries        int
	AdsMandatory        bool
}

// Stats returns the snapshot. No internal infrastructure details (server
// names, resolver accounts/proxies, capacity) are exposed to customers.
func (s *Service) Stats() Stats {
	users := s.Shared.Store.Users(s.InstanceID)
	dl := 0
	for _, u := range users {
		dl += u.Downloads
	}
	pend, run := s.Shared.Queue.Depth()
	return Stats{
		InstanceID: s.InstanceID, Plan: s.Plan, Users: len(users),
		ActiveSubscriptions: s.Shared.Store.ActiveSubscriptions(s.InstanceID),
		Downloads:           dl,
		ResolveUsedToday:    s.Shared.Quota.InstanceUsedToday(s.InstanceID),
		ResolveCapToday:     s.Plan.DailyResolveCap(),
		QueuePending:        pend, QueueRunning: run,
		CacheEntries: s.Shared.Media.Len(),
		AdsMandatory: s.Plan.AdsMandatory(),
	}
}

func (s *Service) publish(subject string, data map[string]any) {
	if s.Shared.Bus == nil {
		return
	}
	// Events are observability/CRM, not correctness: a bus hiccup must not
	// fail a delivered download. Money never flows through here.
	_ = s.Shared.Bus.Publish(context.Background(), subject,
		bus.NewEvent(s.InstanceID, data))
}
