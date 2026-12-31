package service

import (
	"context"
	"errors"
	"sync"
	"testing"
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

type countingResolver struct {
	inner   resolver.Resolver
	mu      sync.Mutex
	calls   int
	block   chan struct{} // when set, Resolve waits for close
	started chan struct{}
	once    sync.Once
}

func (c *countingResolver) Resolve(ctx context.Context, req resolver.Request) (domain.Media, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	if c.started != nil {
		c.once.Do(func() { close(c.started) })
	}
	if c.block != nil {
		<-c.block
	}
	return c.inner.Resolve(ctx, req)
}
func (c *countingResolver) Calls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func newShared(r resolver.Resolver) (*Shared, *bus.Mock) {
	b := &bus.Mock{}
	sh := NewShared(store.New(), quota.New(),
		queue.New(queue.Config{Workers: 4, Capacity: 100, Retries: 1}),
		cache.NewMediaCache(time.Hour, 100), cache.NewFileIDCache(), r, b)
	return sh, b
}

func link(code string) linkparse.Link {
	return linkparse.Link{Source: "instagram", Shortcode: code, Kind: "reel",
		Canonical: "https://www.instagram.com/reel/" + code + "/"}
}

func submitWait(t *testing.T, s *Service, user int64, code string) Result {
	t.Helper()
	tk, err := s.Submit(context.Background(), user, link(code))
	if err != nil {
		t.Fatalf("submit %s: %v", code, err)
	}
	select {
	case r := <-tk.Done:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("timeout waiting for result")
		return Result{}
	}
}

func TestFlowCacheHalfQuotaAndCap(t *testing.T) {
	cr := &countingResolver{inner: resolver.NewMock()}
	sh, b := newShared(cr)
	defer sh.Queue.Close()
	svc := New("inst-a", domain.PlanFree, sh,
		payments.NewFake(nil), &ads.Mock{Allowed: true})

	// Fresh download: cost 2 of 6 half-units.
	r := submitWait(t, svc, 1, "AAAAA11111")
	if r.Err != nil || r.Cached {
		t.Fatalf("fresh: %+v", r)
	}
	if left := sh.Quota.Remaining("inst-a", 1, domain.TierFree); left != 4 {
		t.Fatalf("left=%d want 4", left)
	}
	// Cache hit: cost 1, no new resolve.
	r = submitWait(t, svc, 1, "AAAAA11111")
	if !r.Cached || cr.Calls() != 1 {
		t.Fatalf("cache: %+v calls=%d", r, cr.Calls())
	}
	if left := sh.Quota.Remaining("inst-a", 1, domain.TierFree); left != 3 {
		t.Fatalf("left=%d want 3", left)
	}
	// Two more fresh would need 4 > 3: second is rejected with quota.
	submitWait(t, svc, 1, "BBBBB22222") // left 1
	if _, err := svc.Submit(context.Background(), 1, link("CCCCC33333")); err == nil {
		t.Fatal("over-quota submit accepted")
	} else if se := err.(*Error); se.Kind != KindQuota {
		t.Fatalf("kind=%s want quota", se.Kind)
	}
	// Events were published with instance binding.
	found := false
	for _, p := range b.Snapshot() {
		if p.Subject == bus.SubjectJobCompleted && p.Event.InstanceID == "inst-a" {
			found = true
		}
	}
	if !found {
		t.Fatal("dl.job.completed not published")
	}
}

func TestFailureReleasesQuota(t *testing.T) {
	sh, _ := newShared(resolver.NewMock())
	defer sh.Queue.Close()
	svc := New("inst-a", domain.PlanFree, sh, payments.NewFake(nil), &ads.Mock{Allowed: true})

	r := submitWait(t, svc, 7, "PRIVATE123")
	if r.Err == nil || r.Err.Kind != KindPrivate {
		t.Fatalf("private: %+v", r.Err)
	}
	if left := sh.Quota.Remaining("inst-a", 7, domain.TierFree); left != 6 {
		t.Fatalf("quota eaten by failure: left=%d", left)
	}
	// Transient once then success (queue retry).
	r = submitWait(t, svc, 7, "FLAKY12345")
	if r.Err != nil {
		t.Fatalf("flaky should succeed after retry: %+v", r.Err)
	}
}

func TestDedupeSingleResolveTwoInstances(t *testing.T) {
	cr := &countingResolver{inner: resolver.NewMock(),
		block: make(chan struct{}), started: make(chan struct{})}
	sh, _ := newShared(cr)
	defer sh.Queue.Close()
	a := New("inst-a", domain.PlanFree, sh, payments.NewFake(nil), &ads.Mock{Allowed: true})
	bSvc := New("inst-b", domain.PlanPro, sh, payments.NewFake(nil), &ads.Mock{Allowed: true})

	tkA, err := a.Submit(context.Background(), 1, link("VIRAL99999"))
	if err != nil {
		t.Fatal(err)
	}
	<-cr.started // resolve in flight
	tkB, err := bSvc.Submit(context.Background(), 2, link("VIRAL99999"))
	if err != nil {
		t.Fatal(err)
	}
	if tkB.Status != domain.JobDuplicate {
		t.Fatalf("second submit not deduped: %s", tkB.Status)
	}
	close(cr.block)
	ra, rb := <-tkA.Done, <-tkB.Done
	if ra.Err != nil || rb.Err != nil {
		t.Fatalf("results: %+v %+v", ra.Err, rb.Err)
	}
	if cr.Calls() != 1 {
		t.Fatalf("resolver called %d times, want 1", cr.Calls())
	}
	// First pays fresh (2), joiner pays cache cost (1) — in own instances.
	if left := sh.Quota.Remaining("inst-a", 1, domain.TierFree); left != 4 {
		t.Fatalf("a left=%d want 4", left)
	}
	if left := sh.Quota.Remaining("inst-b", 2, domain.TierFree); left != 5 {
		t.Fatalf("b left=%d want 5", left)
	}
}

func TestConcurrencyBusy(t *testing.T) {
	cr := &countingResolver{inner: resolver.NewMock(),
		block: make(chan struct{}), started: make(chan struct{})}
	sh, _ := newShared(cr)
	defer sh.Queue.Close()
	svc := New("inst-a", domain.PlanFree, sh, payments.NewFake(nil), &ads.Mock{Allowed: true})
	tk, err := svc.Submit(context.Background(), 1, link("AAAAA11111"))
	if err != nil {
		t.Fatal(err)
	}
	<-cr.started
	if _, err := svc.Submit(context.Background(), 1, link("BBBBB22222")); err == nil {
		t.Fatal("second concurrent free job accepted")
	} else if err.(*Error).Kind != KindBusy {
		t.Fatalf("kind=%s want busy", err.(*Error).Kind)
	}
	close(cr.block)
	<-tk.Done
}

func TestGateFailClosedAndJoinFirst(t *testing.T) {
	sh, _ := newShared(resolver.NewMock())
	defer sh.Queue.Close()
	// Gate error → blocked, not free passage.
	svc := New("inst-a", domain.PlanFree, sh, payments.NewFake(nil),
		&ads.Mock{Err: ads.ErrUnavailable})
	if _, err := svc.Submit(context.Background(), 1, link("AAAAA11111")); err == nil {
		t.Fatal("gate error allowed submit")
	}
	// Nil gate on free instance → fail closed.
	svc2 := New("inst-a", domain.PlanFree, sh, payments.NewFake(nil), nil)
	if _, err := svc2.Submit(context.Background(), 1, link("AAAAA11111")); err == nil {
		t.Fatal("nil gate allowed submit")
	}
	// Not joined → join-first with targets.
	svc3 := New("inst-a", domain.PlanFree, sh, payments.NewFake(nil),
		&ads.Mock{Allowed: false, JoinURLs: []string{"https://t.me/example"}})
	_, err := svc3.Submit(context.Background(), 1, link("AAAAA11111"))
	se, ok := err.(*Error)
	if !ok || se.Kind != KindJoinFirst || len(se.JoinURLs) != 1 {
		t.Fatalf("join gate: %v", err)
	}
}

func TestBuySubscriptionIdempotentAndFailClosed(t *testing.T) {
	sh, _ := newShared(resolver.NewMock())
	defer sh.Queue.Close()
	fake := payments.NewFake(map[int64]int64{1: 2000, 2: 100})
	svc := New("inst-a", domain.PlanPro, sh, fake, &ads.Mock{Allowed: true})
	ctx := context.Background()

	sub, rcpt, err := svc.BuySubscription(ctx, 1, domain.TierPro, 3, "attempt-1")
	if err != nil || rcpt.AmountMilliTON != 1500 {
		t.Fatalf("buy: %+v %+v %v", sub, rcpt, err)
	}
	if sh.Store.TierOf("inst-a", 1) != domain.TierPro {
		t.Fatal("tier not granted")
	}
	// Double-tap with same attempt: same receipt, no second charge/extend.
	sub2, rcpt2, err := svc.BuySubscription(ctx, 1, domain.TierPro, 3, "attempt-1")
	if err != nil || rcpt2.ID != rcpt.ID || !sub2.ExpiresAt.Equal(sub.ExpiresAt) ||
		fake.Charges != 1 {
		t.Fatalf("double tap: %+v %+v charges=%d", sub2, rcpt2, fake.Charges)
	}
	// Insufficient balance: no grant.
	if _, _, err := svc.BuySubscription(ctx, 2, domain.TierVIP, 1, "a2"); !errors.Is(err, payments.ErrInsufficient) {
		t.Fatalf("insufficient: %v", err)
	}
	if sh.Store.TierOf("inst-a", 2) != domain.TierFree {
		t.Fatal("subscription granted without payment")
	}
	// Nil checkout: fail closed.
	svcNil := New("inst-a", domain.PlanPro, sh, nil, &ads.Mock{Allowed: true})
	if _, _, err := svcNil.BuySubscription(ctx, 1, domain.TierPro, 1, "a3"); !errors.Is(err, payments.ErrUnavailable) {
		t.Fatalf("nil checkout: %v", err)
	}
	// Bad months/tier rejected server-side.
	if _, _, err := svc.BuySubscription(ctx, 1, domain.TierPro, 99, "a4"); err == nil {
		t.Fatal("99 months accepted")
	}
}

// The mandatory isolation test: two instances sharing infrastructure must
// not see or affect each other's users, quota, file_ids, prices,
// settings, blocklists or subscriptions.
func TestInstanceIsolation(t *testing.T) {
	sh, _ := newShared(resolver.NewMock())
	defer sh.Queue.Close()
	fake := payments.NewFake(map[int64]int64{1: 5000})
	a := New("inst-a", domain.PlanFree, sh, fake, &ads.Mock{Allowed: true})
	bSvc := New("inst-b", domain.PlanBusiness, sh, fake, &ads.Mock{Allowed: true})
	ctx := context.Background()

	// Same telegram user id in both bots: fully separate records.
	sh.Store.TouchUser("inst-a", 1, "fa")
	submitWait(t, a, 1, "AAAAA11111")
	a.RememberFileID(domain.Media{Source: "instagram", Shortcode: "AAAAA11111"}, "file-a")

	if got := sh.Store.Users("inst-b"); len(got) != 0 {
		t.Fatalf("users leaked to b: %+v", got)
	}
	if _, ok := sh.FileIDs.Get("inst-b", "instagram:AAAAA11111"); ok {
		t.Fatal("file_id leaked across instances")
	}
	if left := sh.Quota.Remaining("inst-b", 1, domain.TierFree); left != 6 {
		t.Fatalf("quota leaked: b left=%d", left)
	}
	// Prices/settings are per instance.
	sh.Store.SetPrice("inst-a", domain.TierPro, 700)
	if p, _ := sh.Store.Price("inst-b", domain.TierPro); p != 500 {
		t.Fatalf("price leaked: %d", p)
	}
	// Subscription in a does not grant tier in b.
	if _, _, err := a.BuySubscription(ctx, 1, domain.TierPro, 1, "iso-1"); err != nil {
		t.Fatal(err)
	}
	if sh.Store.TierOf("inst-b", 1) != domain.TierFree {
		t.Fatal("subscription leaked across instances")
	}
	// Blocklist in a does not block b; global takedown blocks both.
	sh.Store.BlockContent("inst-a", "BBBBB22222")
	if _, err := a.Submit(ctx, 9, link("BBBBB22222")); err == nil {
		t.Fatal("blocked content accepted in a")
	}
	r := submitWait(t, bSvc, 9, "BBBBB22222")
	if r.Err != nil {
		t.Fatalf("a's blocklist affected b: %+v", r.Err)
	}
	bSvc.TakedownGlobal("instagram", "BBBBB22222")
	if _, err := bSvc.Submit(ctx, 10, link("BBBBB22222")); err == nil {
		t.Fatal("global takedown not enforced")
	}
	if _, ok := sh.Media.Get("instagram:BBBBB22222"); ok {
		t.Fatal("takedown did not purge layer-1 cache")
	}
	// Stats are per instance.
	if a.Stats().Users == bSvc.Stats().Users && a.Stats().Downloads == bSvc.Stats().Downloads {
		t.Fatal("stats identical across instances; likely leaking")
	}
}

func TestReportCreatesTakedown(t *testing.T) {
	sh, b := newShared(resolver.NewMock())
	defer sh.Queue.Close()
	svc := New("inst-a", domain.PlanFree, sh, payments.NewFake(nil), &ads.Mock{Allowed: true})
	td := svc.Report(5, "AAAAA11111")
	if td.ID == "" || len(sh.Store.Takedowns("inst-a")) != 1 {
		t.Fatalf("takedown not recorded: %+v", td)
	}
	found := false
	for _, s := range b.Subjects() {
		if s == bus.SubjectTakedownRequested {
			found = true
		}
	}
	if !found {
		t.Fatal("dl.takedown.requested not published")
	}
}
