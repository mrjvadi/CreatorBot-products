package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/draw"
	"github.com/mrjvadi/products/giveaway/internal/platform"
	"github.com/mrjvadi/products/giveaway/internal/service"
	"github.com/mrjvadi/products/giveaway/internal/store"
	"github.com/mrjvadi/products/giveaway/internal/testfake"
)

type harness struct {
	svc   *service.Service
	st    *store.Memory
	clock *testfake.Clock
	bus   *testfake.Bus
	mem   *testfake.Membership
	pay   *testfake.Payments
	ctx   context.Context
}

func newHarness() *harness {
	clock := &testfake.Clock{T: time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)}
	st := store.NewMemory()
	h := &harness{st: st, clock: clock, bus: &testfake.Bus{}, mem: testfake.NewMembership(),
		pay: &testfake.Payments{}, ctx: context.Background()}
	h.svc = service.New(service.Deps{
		Store: st, Bus: h.bus, Membership: h.mem, Payments: h.pay, Clock: clock,
		Seal:   func(b []byte) ([]byte, error) { return append([]byte("sealed:"), b...), nil },
		Unseal: func(b []byte) ([]byte, error) { return b[len("sealed:"):], nil },
	})
	_ = st.PutInstance(&domain.Instance{ID: "inst-a", OwnerID: 1, BotUsername: "BotA",
		Plan: domain.PlanPro, DefaultLang: "fa", Settings: domain.DefaultSettings()})
	_ = st.PutInstance(&domain.Instance{ID: "inst-b", OwnerID: 2, BotUsername: "BotB",
		Plan: domain.PlanFree, DefaultLang: "en", Settings: domain.DefaultSettings()})
	return h
}

func (h *harness) campaign(t *testing.T, instanceID string, owner int64) *domain.Campaign {
	t.Helper()
	c, err := h.svc.CreateCampaign(h.ctx, instanceID, owner, service.CreateCampaignInput{
		Title: "قرعه‌کشی", PrizeText: "اشتراک یک‌ماهه", WinnersCount: 1,
		StartsAt: h.clock.T, EndsAt: h.clock.T.Add(10 * 24 * time.Hour),
		Channels:    []domain.Channel{{ChatID: -100, Title: "کانال", InviteLink: "https://t.me/x"}},
		BaseTickets: 1, InvitePoints: 2, InviteCapPerUser: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	c, err = h.svc.PublishCampaign(h.ctx, instanceID, c.ID, owner)
	if err != nil {
		t.Fatal(err)
	}
	if c.SeedCommitment == "" {
		t.Fatal("commitment not published at publish time")
	}
	return c
}

func (h *harness) join(t *testing.T, instanceID, campaignID string, user int64, code string) *service.JoinResult {
	t.Helper()
	res, err := h.svc.Join(h.ctx, instanceID, campaignID, service.JoinInput{
		TelegramID: user, DisplayName: "کاربر", InviteCode: code, AccountAgeDays: 365,
	})
	if err != nil {
		t.Fatalf("join %d: %v", user, err)
	}
	return res
}

// چرخه کامل: شرکت، دعوت pending، ماندگاری 72 ساعت، قطعی‌شدن، قرعه قابل ممیزی، ادعا، تحویل.
func TestFullLifecycle(t *testing.T) {
	h := newHarness()
	c := h.campaign(t, "inst-a", 1)
	a := h.join(t, "inst-a", c.ID, 100, "")
	b := h.join(t, "inst-a", c.ID, 200, a.Participant.InviteCode)
	_ = b
	// امتیاز دعوت اول pending است، نه قطعی.
	conf, pend, _, _ := h.svc.Score("inst-a", c.ID, 100)
	if conf != 1 || pend != 2 {
		t.Fatalf("score conf=%d pend=%d, want 1/2", conf, pend)
	}
	// بعد از 72 ساعت ماندگاری قطعی می‌شود.
	h.clock.Advance(73 * time.Hour)
	h.svc.Tick(h.ctx)
	conf, pend, rank, _ := h.svc.Score("inst-a", c.ID, 100)
	if conf != 3 || pend != 0 || rank != 1 {
		t.Fatalf("after retention conf=%d pend=%d rank=%d, want 3/0/1", conf, pend, rank)
	}
	// بستن و قرعه؛ بسته ممیزی باید راستی‌آزمایی شود.
	res, err := h.svc.CloseAndDraw(h.ctx, "inst-a", c.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Winners) != 1 || res.SnapshotHash == "" || res.SeedRevealed == "" {
		t.Fatalf("bad draw result %+v", res)
	}
	picked := append(append([]int64{}, res.Winners...), res.Alternates...)
	if !draw.Verify(res.Commitment, res.SeedRevealed, res.Snapshot, picked) {
		t.Fatal("audit bundle does not verify")
	}
	// برنده ادعا می‌کند و برگزارکننده با تأیید تحویل را ثبت می‌کند.
	winner := res.Winners[0]
	if _, err := h.svc.ClaimPrize(h.ctx, "inst-a", c.ID, winner); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.MarkDelivered(h.ctx, "inst-a", c.ID, 1, 1, false); !errors.Is(err, service.ErrConfirmNeeded) {
		t.Fatalf("deliver without confirm: %v", err)
	}
	if err := h.svc.MarkDelivered(h.ctx, "inst-a", c.ID, 1, 1, true); err != nil {
		t.Fatal(err)
	}
	got, _ := h.svc.Campaign("inst-a", c.ID)
	if got.Status != domain.StatusSettled {
		t.Fatalf("status = %s, want settled", got.Status)
	}
	// رویدادهای NATS منتشر شده‌اند.
	subjects := map[string]bool{}
	for _, s := range h.bus.Subjects() {
		subjects[s] = true
	}
	for _, want := range []string{platform.SubjectCampaignPublished, platform.SubjectParticipantJoined,
		platform.SubjectInviteConfirmed, platform.SubjectCampaignDrawn, platform.SubjectPrizeDelivered} {
		if !subjects[want] {
			t.Errorf("missing NATS event %s", want)
		}
	}
}

// خروج دعوت‌شده قبل از ماندگاری امتیاز را باطل می‌کند؛ حتی بعد از قطعی‌شدن تا 168 ساعت.
func TestInviteRevokedWhenInviteeLeaves(t *testing.T) {
	h := newHarness()
	c := h.campaign(t, "inst-a", 1)
	a := h.join(t, "inst-a", c.ID, 100, "")
	h.join(t, "inst-a", c.ID, 200, a.Participant.InviteCode)
	h.mem.Set(-100, 200, false) // دعوت‌شده از کانال شرطی خارج شد
	h.clock.Advance(25 * time.Hour)
	h.svc.Tick(h.ctx)
	conf, pend, _, _ := h.svc.Score("inst-a", c.ID, 100)
	if conf != 1 || pend != 0 {
		t.Fatalf("after leave conf=%d pend=%d, want 1/0", conf, pend)
	}
}

// fail-closed: چک عضویت نامشخص یعنی شرکت نمی‌شود؛ عضو نبودن هم همین‌طور.
func TestJoinFailClosed(t *testing.T) {
	h := newHarness()
	c := h.campaign(t, "inst-a", 1)
	h.mem.Unknown[[2]int64{-100, 100}] = true
	if _, err := h.svc.Join(h.ctx, "inst-a", c.ID, service.JoinInput{TelegramID: 100}); !errors.Is(err, service.ErrCheckUnknown) {
		t.Fatalf("unknown check: %v", err)
	}
	h.mem.Set(-100, 101, false)
	if _, err := h.svc.Join(h.ctx, "inst-a", c.ID, service.JoinInput{TelegramID: 101}); !errors.Is(err, service.ErrNotMember) {
		t.Fatalf("not member: %v", err)
	}
	// کانال غیرقابل‌چک در ساخت کمپین رد می‌شود.
	h.mem.Uncovered[-200] = true
	if _, err := h.svc.CreateCampaign(h.ctx, "inst-a", 1, service.CreateCampaignInput{
		Title: "x", PrizeText: "y", WinnersCount: 1, StartsAt: h.clock.T, EndsAt: h.clock.T.Add(time.Hour),
		Channels: []domain.Channel{{ChatID: -200}}, BaseTickets: 1,
	}); err == nil {
		t.Fatal("uncheckable channel accepted")
	}
}

// ضدتقلب: خوددعوتی، حساب تکراری، ربات، شرکت برگزارکننده، حلقه دعوت.
func TestAntiFraud(t *testing.T) {
	h := newHarness()
	c := h.campaign(t, "inst-a", 1)
	a := h.join(t, "inst-a", c.ID, 100, "")
	// شرکت تکراری امتیاز دوبل نمی‌سازد.
	if _, err := h.svc.Join(h.ctx, "inst-a", c.ID, service.JoinInput{TelegramID: 100, InviteCode: a.Participant.InviteCode}); !errors.Is(err, service.ErrAlreadyJoined) {
		t.Fatalf("duplicate join: %v", err)
	}
	// ربات شرکت داده نمی‌شود.
	if _, err := h.svc.Join(h.ctx, "inst-a", c.ID, service.JoinInput{TelegramID: 300, IsBot: true}); !errors.Is(err, service.ErrBotAccount) {
		t.Fatalf("bot join: %v", err)
	}
	// برگزارکننده در کمپین خودش شرکت نمی‌کند.
	if _, err := h.svc.Join(h.ctx, "inst-a", c.ID, service.JoinInput{TelegramID: 1}); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("owner join: %v", err)
	}
	// اکانت تازه پرچم بازبینی می‌خورد ولی خودکار حذف نمی‌شود.
	if _, err := h.svc.Join(h.ctx, "inst-a", c.ID, service.JoinInput{TelegramID: 400, AccountAgeDays: 1}); err != nil {
		t.Fatal(err)
	}
	flags := h.svc.Flags("inst-a", c.ID)
	found := false
	for _, f := range flags {
		if f.TelegramID == 400 && f.Rule == "risky_account" {
			found = true
		}
	}
	if !found {
		t.Fatal("risky account not flagged")
	}
	// حذف متقلب تأیید و دلیل می‌خواهد و در audit ثبت می‌شود.
	if err := h.svc.Disqualify(h.ctx, "inst-a", c.ID, 1, 400, false, "فیک"); !errors.Is(err, service.ErrConfirmNeeded) {
		t.Fatalf("disqualify without confirm: %v", err)
	}
	if err := h.svc.Disqualify(h.ctx, "inst-a", c.ID, 1, 400, true, "اکانت فیک"); err != nil {
		t.Fatal(err)
	}
	if len(h.st.Audit("inst-a")) == 0 {
		t.Fatal("audit log empty")
	}
}

// جداسازی دو instance: هیچ داده‌ای از مشتری دیگر دیده یا دست‌کاری نمی‌شود.
func TestInstanceIsolation(t *testing.T) {
	h := newHarness()
	ca := h.campaign(t, "inst-a", 1)
	cb := h.campaign(t, "inst-b", 2)
	a := h.join(t, "inst-a", ca.ID, 100, "")
	h.join(t, "inst-b", cb.ID, 100, "") // همان کاربر در ربات دیگر

	// کمپین A از instance B دیده نمی‌شود.
	if _, err := h.svc.Campaign("inst-b", ca.ID); !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("cross-instance campaign read: %v", err)
	}
	// کد دعوت A در کمپین B امتیاز نمی‌سازد.
	res, err := h.svc.Join(h.ctx, "inst-b", cb.ID, service.JoinInput{TelegramID: 200, InviteCode: a.Participant.InviteCode, AccountAgeDays: 365})
	if err != nil {
		t.Fatal(err)
	}
	if res.Participant.InvitedBy != 0 {
		t.Fatal("invite code leaked across instances")
	}
	// مالک B نمی‌تواند کمپین A را ببندد یا شرکت‌کننده‌اش را حذف کند.
	if _, err := h.svc.CloseAndDraw(h.ctx, "inst-a", ca.ID, 2); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("cross-instance close: %v", err)
	}
	if err := h.svc.Disqualify(h.ctx, "inst-a", ca.ID, 2, 100, true, "x"); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("cross-instance disqualify: %v", err)
	}
	// شرکت‌کننده‌ها و لیدربورد جدا هستند.
	if got := len(h.svc.Participants("inst-a", ca.ID)); got != 1 {
		t.Fatalf("inst-a participants = %d", got)
	}
	if got := len(h.svc.Participants("inst-b", cb.ID)); got != 2 {
		t.Fatalf("inst-b participants = %d", got)
	}
}

// سقف پلن رایگان و انقضای اشتراک (fail-closed به رایگان).
func TestPlanLimitsAndExpiry(t *testing.T) {
	h := newHarness()
	// رایگان: فقط 1 کمپین فعال و حداکثر 2 کانال.
	_ = h.campaign(t, "inst-b", 2)
	c2, err := h.svc.CreateCampaign(h.ctx, "inst-b", 2, service.CreateCampaignInput{
		Title: "دوم", PrizeText: "x", WinnersCount: 1, StartsAt: h.clock.T, EndsAt: h.clock.T.Add(time.Hour),
		Channels: []domain.Channel{{ChatID: -100}}, BaseTickets: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.PublishCampaign(h.ctx, "inst-b", c2.ID, 2); !errors.Is(err, service.ErrPlanLimit) {
		t.Fatalf("free plan second campaign: %v", err)
	}
	if _, err := h.svc.CreateCampaign(h.ctx, "inst-b", 2, service.CreateCampaignInput{
		Title: "x", PrizeText: "y", WinnersCount: 1, StartsAt: h.clock.T, EndsAt: h.clock.T.Add(time.Hour),
		Channels: []domain.Channel{{ChatID: -1}, {ChatID: -2}, {ChatID: -3}}, BaseTickets: 1,
	}); !errors.Is(err, service.ErrPlanLimit) {
		t.Fatalf("free plan channels: %v", err)
	}
	// اشتراک منقضی‌شده Pro به رایگان برمی‌گردد.
	inst, _ := h.st.Instance("inst-a")
	inst.PlanExpiresAt = h.clock.T.Add(-time.Hour)
	_ = h.st.PutInstance(inst)
	if got := inst.EffectivePlan(h.clock.T); got != domain.PlanFree {
		t.Fatalf("expired plan = %s", got)
	}
}

// ادعای منقضی به جایگزینِ ازپیش‌انتخاب‌شده می‌رسد.
func TestClaimExpiryReplacedByAlternate(t *testing.T) {
	h := newHarness()
	c := h.campaign(t, "inst-a", 1)
	h.join(t, "inst-a", c.ID, 100, "")
	h.join(t, "inst-a", c.ID, 200, "")
	h.join(t, "inst-a", c.ID, 300, "")
	res, err := h.svc.CloseAndDraw(h.ctx, "inst-a", c.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Alternates) != 1 {
		t.Fatalf("alternates = %v", res.Alternates)
	}
	h.clock.Advance(73 * time.Hour) // مهلت ادعا 72 ساعت
	h.svc.Tick(h.ctx)
	claims := h.svc.Claims("inst-a", c.ID)
	var pending *domain.Claim
	for _, cl := range claims {
		if cl.Status == "pending" {
			pending = cl
		}
	}
	if pending == nil || pending.TelegramID != res.Alternates[0] {
		t.Fatalf("alternate claim = %+v, want winner %d", pending, res.Alternates[0])
	}
}

// خرید اشتراک فقط از رابط ماژول پرداخت مشترک می‌گذرد.
func TestSubscriptionUsesSharedPaymentsOnly(t *testing.T) {
	h := newHarness()
	ref, err := h.svc.StartSubscription(h.ctx, "inst-a", 1, domain.PlanPro, 3)
	if err != nil {
		t.Fatal(err)
	}
	if ref == "" || len(h.pay.Calls) != 1 {
		t.Fatalf("payments calls = %v", h.pay.Calls)
	}
	if _, err := h.svc.StartSubscription(h.ctx, "inst-a", 999, domain.PlanPro, 1); !errors.Is(err, service.ErrForbidden) {
		t.Fatalf("non-owner subscription: %v", err)
	}
}

// قواعد بعد از انتشار قفل‌اند؛ تمدید فقط یک بار.
func TestRulesLockedAndExtendOnce(t *testing.T) {
	h := newHarness()
	c := h.campaign(t, "inst-a", 1)
	if _, err := h.svc.PublishCampaign(h.ctx, "inst-a", c.ID, 1); err == nil {
		t.Fatal("re-publish accepted")
	}
	if _, err := h.svc.ExtendCampaign("inst-a", c.ID, 1, c.EndsAt.Add(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.ExtendCampaign("inst-a", c.ID, 1, c.EndsAt.Add(48*time.Hour)); err == nil {
		t.Fatal("second extend accepted")
	}
}
