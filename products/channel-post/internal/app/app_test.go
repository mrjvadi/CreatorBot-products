package app_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/channel-post/internal/app"
	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
	"github.com/mrjvadi/products/channel-post/internal/pay"
	"github.com/mrjvadi/products/channel-post/internal/store"
	"github.com/mrjvadi/products/channel-post/internal/telegram"
)

type fixture struct {
	svc *app.Service
	tg  *telegram.Fake
	bus *bus.Mock
	now time.Time
}

func newFixture(plan domain.Plan) *fixture {
	f := &fixture{tg: telegram.NewFake(), bus: bus.NewMock(),
		now: time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)}
	st, _ := store.NewMemory("")
	f.svc = app.New(st, f.bus, pay.StaticGateway{Info: pay.PlanInfo{Plan: plan}},
		f.tg, app.StaticAds{Text: "📢 تبلیغ", URL: "https://t.me/ad", OK: true}, "test-salt")
	f.svc.Now = func() time.Time { return f.now }
	return f
}

func (f *fixture) setup(t *testing.T, inst string, owner int64) domain.Channel {
	t.Helper()
	if err := f.svc.EnsureOwner(inst, owner); err != nil {
		t.Fatal(err)
	}
	ch, err := f.svc.ConnectChannel(context.Background(), inst, owner, -1001, "کانال تست", "test", domain.KindChannel, true, true)
	if err != nil {
		t.Fatal(err)
	}
	return ch
}

func (f *fixture) post(t *testing.T, inst string, owner int64, chID, text string) domain.Publication {
	t.Helper()
	ctx := context.Background()
	c, err := f.svc.CreateContent(ctx, inst, owner, domain.Content{Text: text})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := f.svc.Publish(ctx, inst, owner, app.PublishRequest{
		ContentID: c.ID, ChannelIDs: []string{chID}, IdempotencyKey: "k-" + text})
	if err != nil {
		t.Fatal(err)
	}
	return pub
}

func TestPublishMultiDestinationPartialFailure(t *testing.T) {
	f := newFixture(domain.PlanPro)
	ctx := context.Background()
	ch1 := f.setup(t, "inst-a", 1)
	ch2, err := f.svc.ConnectChannel(ctx, "inst-a", 1, -1002, "کانال دوم", "two", domain.KindChannel, true, true)
	if err != nil {
		t.Fatal(err)
	}
	f.tg.FailChat[-1002] = telegram.ErrNotAdmin
	c, _ := f.svc.CreateContent(ctx, "inst-a", 1, domain.Content{Text: "سلام"})
	pub, err := f.svc.Publish(ctx, "inst-a", 1, app.PublishRequest{
		ContentID: c.ID, ChannelIDs: []string{ch1.ID, ch2.ID}, IdempotencyKey: "k1"})
	if err != nil {
		t.Fatal(err)
	}
	// Double-tap: same idempotency key returns the same publication.
	again, err := f.svc.Publish(ctx, "inst-a", 1, app.PublishRequest{
		ContentID: c.ID, ChannelIDs: []string{ch1.ID}, IdempotencyKey: "k1"})
	if err != nil || again.ID != pub.ID {
		t.Fatalf("idempotency broken: %v %s vs %s", err, again.ID, pub.ID)
	}
	sent, failed := f.svc.DeliverPending(ctx, "inst-a")
	if sent != 1 || failed != 1 {
		t.Fatalf("sent=%d failed=%d", sent, failed)
	}
	got, _ := f.svc.Store.Publication("inst-a", pub.ID)
	if got.State != domain.PubPartial {
		t.Fatalf("state=%s want partial", got.State)
	}
	// The broken channel is now marked lost; re-delivery sends nothing twice.
	ch2after, _ := f.svc.Store.Channel("inst-a", ch2.ID)
	if ch2after.State != domain.ChannelLost {
		t.Fatalf("channel state=%s want lost", ch2after.State)
	}
	sent, _ = f.svc.DeliverPending(ctx, "inst-a")
	if sent != 0 || len(f.tg.Sent) != 1 {
		t.Fatalf("duplicate send: sent=%d total=%d", sent, len(f.tg.Sent))
	}
}

func TestFreePlanMandatoryAdAndNoOptOut(t *testing.T) {
	f := newFixture(domain.PlanFree)
	ch := f.setup(t, "inst-free", 1)
	f.post(t, "inst-free", 1, ch.ID, "پست رایگان")
	f.svc.DeliverPending(context.Background(), "inst-free")
	if len(f.tg.Sent) != 1 {
		t.Fatalf("sent=%d", len(f.tg.Sent))
	}
	rows := f.tg.Sent[0].Buttons
	found := false
	for _, row := range rows {
		for _, b := range row {
			if b.Kind == domain.ButtonAd {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("free post must carry the platform ad button")
	}
	// No proposal/approval path exists on free (server-side refusal).
	if _, err := f.svc.ProposeAd(context.Background(), "inst-free", "c1", ch.ID, "x", "https://t.me/x"); !errors.Is(err, app.ErrForbidden) {
		t.Fatalf("propose on free: %v", err)
	}
	// Channel cap: free = 1.
	if _, err := f.svc.ConnectChannel(context.Background(), "inst-free", 1, -1009, "دوم", "x", domain.KindChannel, true, true); !errors.Is(err, app.ErrLimit) {
		t.Fatalf("free channel cap: %v", err)
	}
}

func TestFreePlanAdsUnavailableWaits(t *testing.T) {
	f := newFixture(domain.PlanFree)
	f.svc.Ads = app.StaticAds{Err: errors.New("ads down")}
	ch := f.setup(t, "inst-free", 1)
	pub := f.post(t, "inst-free", 1, ch.ID, "پست")
	f.svc.DeliverPending(context.Background(), "inst-free")
	if len(f.tg.Sent) != 0 {
		t.Fatal("free post must not go out ad-free when ad network is unreachable")
	}
	ds := f.svc.Store.DeliveriesOf("inst-free", pub.ID)
	if ds[0].State != domain.DeliveryPending || ds[0].RetryAfter == nil {
		t.Fatalf("delivery=%+v want pending with retry", ds[0])
	}
}

func TestPaidAdOnlyAfterApproval(t *testing.T) {
	f := newFixture(domain.PlanPro)
	ctx := context.Background()
	ch := f.setup(t, "inst-pro", 1)
	// Owner opts the channel in, campaign proposed but not yet approved.
	ch.AdsOptIn = true
	_ = f.svc.Store.PutChannel(ch)
	ad, err := f.svc.ProposeAd(ctx, "inst-pro", "camp1", ch.ID, "تبلیغ تأییدشده", "https://t.me/ad2")
	if err != nil {
		t.Fatal(err)
	}
	f.post(t, "inst-pro", 1, ch.ID, "قبل از تأیید")
	f.svc.DeliverPending(ctx, "inst-pro")
	for _, row := range f.tg.Sent[0].Buttons {
		for _, b := range row {
			if b.Kind == domain.ButtonAd {
				t.Fatal("unapproved ad must not appear")
			}
		}
	}
	if _, err := f.svc.DecideAd(ctx, "inst-pro", 1, ad.ID, true); err != nil {
		t.Fatal(err)
	}
	f.post(t, "inst-pro", 1, ch.ID, "بعد از تأیید")
	f.svc.DeliverPending(ctx, "inst-pro")
	found := false
	for _, row := range f.tg.Sent[1].Buttons {
		for _, b := range row {
			if b.Kind == domain.ButtonAd {
				found = true
			}
		}
	}
	if !found {
		t.Fatal("approved ad should appear")
	}
}

func TestScheduledMissedAndAutoDelete(t *testing.T) {
	f := newFixture(domain.PlanPro)
	ctx := context.Background()
	ch := f.setup(t, "inst-a", 1)
	c, _ := f.svc.CreateContent(ctx, "inst-a", 1, domain.Content{Text: "زمان‌بندی"})
	past := f.now.Add(-7 * time.Hour) // beyond 6h late window
	pub, err := f.svc.Publish(ctx, "inst-a", 1, app.PublishRequest{
		ContentID: c.ID, ChannelIDs: []string{ch.ID}, ScheduledAt: &past, IdempotencyKey: "sched1"})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.Tick(ctx, "inst-a")
	got, _ := f.svc.Store.Publication("inst-a", pub.ID)
	if got.State != domain.PubMissed {
		t.Fatalf("state=%s want missed", got.State)
	}
	if len(f.tg.Sent) != 0 {
		t.Fatal("missed post must not be sent")
	}
	// Auto-delete: publish with 60s delete, advance clock, sweep.
	c2, _ := f.svc.CreateContent(ctx, "inst-a", 1, domain.Content{Text: "موقت"})
	pub2, err := f.svc.Publish(ctx, "inst-a", 1, app.PublishRequest{
		ContentID: c2.ID, ChannelIDs: []string{ch.ID}, DeleteAfterSec: 60, IdempotencyKey: "tmp1"})
	if err != nil {
		t.Fatal(err)
	}
	f.svc.DeliverPending(ctx, "inst-a")
	f.now = f.now.Add(2 * time.Minute)
	if n := f.svc.SweepDeletes(ctx, "inst-a"); n != 1 {
		t.Fatalf("swept=%d", n)
	}
	ds := f.svc.Store.DeliveriesOf("inst-a", pub2.ID)
	if ds[0].State != domain.DeliveryDeleted || len(f.tg.Deleted) == 0 {
		t.Fatalf("delivery=%+v deleted=%v", ds[0], f.tg.Deleted)
	}
}

func TestRateLimitAndUnknownNotRetried(t *testing.T) {
	f := newFixture(domain.PlanPro)
	ctx := context.Background()
	ch := f.setup(t, "inst-a", 1)
	f.tg.FailNext = &telegram.RateLimitError{RetryAfter: time.Minute}
	pub := f.post(t, "inst-a", 1, ch.ID, "محدودیت")
	f.svc.DeliverPending(ctx, "inst-a")
	ds := f.svc.Store.DeliveriesOf("inst-a", pub.ID)
	if ds[0].State != domain.DeliveryPending || ds[0].LastErrorKind != "rate_limited" {
		t.Fatalf("delivery=%+v", ds[0])
	}
	// Unknown outcome: final, never blindly retried.
	f2 := newFixture(domain.PlanPro)
	ch2 := f2.setup(t, "inst-a", 1)
	f2.tg.FailNext = telegram.ErrUnknown
	pub2 := f2.post(t, "inst-a", 1, ch2.ID, "نامشخص")
	f2.svc.DeliverPending(ctx, "inst-a")
	ds2 := f2.svc.Store.DeliveriesOf("inst-a", pub2.ID)
	if ds2[0].State != domain.DeliveryUnknown {
		t.Fatalf("delivery=%+v want unknown", ds2[0])
	}
	f2.svc.DeliverPending(ctx, "inst-a")
	if len(f2.tg.Sent) != 0 {
		t.Fatal("unknown delivery must not be resent")
	}
}

func TestValidationAndPermissions(t *testing.T) {
	f := newFixture(domain.PlanPro)
	ctx := context.Background()
	f.setup(t, "inst-a", 1)
	// Unsafe button URL rejected.
	if _, err := f.svc.CreateContent(ctx, "inst-a", 1, domain.Content{Text: "x",
		Buttons: [][]domain.Button{{{Text: "کلیک", Kind: domain.ButtonURL, URL: "javascript:alert(1)"}}}}); err == nil {
		t.Fatal("javascript: URL must be rejected")
	}
	// Over-long text rejected.
	if _, err := f.svc.CreateContent(ctx, "inst-a", 1, domain.Content{
		Text: strings.Repeat("ا", app.MaxTextLen+1)}); err == nil {
		t.Fatal("over-long text must be rejected")
	}
	// Stranger has no access; admin without send perm cannot publish.
	if _, err := f.svc.CreateContent(ctx, "inst-a", 999, domain.Content{Text: "x"}); !errors.Is(err, app.ErrForbidden) {
		t.Fatalf("stranger: %v", err)
	}
	if err := f.svc.AddAdmin(ctx, "inst-a", 1, 2, []domain.Perm{domain.PermCompose}); err != nil {
		t.Fatal(err)
	}
	c, err := f.svc.CreateContent(ctx, "inst-a", 2, domain.Content{Text: "از ادمین"})
	if err != nil {
		t.Fatal(err)
	}
	channels := f.svc.Store.Channels("inst-a")
	if _, err := f.svc.Publish(ctx, "inst-a", 2, app.PublishRequest{
		ContentID: c.ID, ChannelIDs: []string{channels[0].ID}}); !errors.Is(err, app.ErrForbidden) {
		t.Fatalf("admin without send perm: %v", err)
	}
	// Nobody grants more than they have.
	if err := f.svc.AddAdmin(ctx, "inst-a", 2, 3, []domain.Perm{domain.PermSend}); !errors.Is(err, app.ErrForbidden) {
		t.Fatalf("privilege escalation: %v", err)
	}
}

func TestPlanLookupFailureFailsClosedToFree(t *testing.T) {
	f := newFixture(domain.PlanBusiness)
	f.svc.Pay = pay.StaticGateway{Err: errors.New("botpay down")}
	if got := f.svc.Plan(context.Background(), "inst-a"); got != domain.PlanFree {
		t.Fatalf("plan=%s want free on lookup failure", got)
	}
}

func TestClicksDedupeAndAdminExcluded(t *testing.T) {
	f := newFixture(domain.PlanPro)
	ch := f.setup(t, "inst-a", 1)
	pub := f.post(t, "inst-a", 1, ch.ID, "کلیک")
	f.svc.DeliverPending(context.Background(), "inst-a")
	d := f.svc.Store.DeliveriesOf("inst-a", pub.ID)[0]
	if !f.svc.RecordClick("inst-a", d.ID, "like", 555) {
		t.Fatal("first click should count")
	}
	if f.svc.RecordClick("inst-a", d.ID, "like", 555) {
		t.Fatal("duplicate click inside window must not count")
	}
	if f.svc.RecordClick("inst-a", d.ID, "like", 1) {
		t.Fatal("owner click must not count")
	}
	st := f.svc.StatsSince("inst-a", f.now.Add(-time.Hour))
	if st.Clicks != 1 || st.Sent != 1 {
		t.Fatalf("stats=%+v", st)
	}
}
