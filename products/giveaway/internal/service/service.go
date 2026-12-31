// Package service منطق محصول است: چرخه عمر کمپین، شرکت و دعوت با ماندگاری،
// قرعه قابل ممیزی، ادعا و جایگزین، ضدتقلب. همه عملیات instance_id می‌گیرند و
// مالکیت را خود سرویس چک می‌کند؛ شناسه در callback یا URL به‌تنهایی مجوز نیست.
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/draw"
	"github.com/mrjvadi/products/giveaway/internal/platform"
	"github.com/mrjvadi/products/giveaway/internal/store"
)

var (
	ErrNotFound       = errors.New("service: not found")
	ErrForbidden      = errors.New("service: forbidden")
	ErrInvalid        = errors.New("service: invalid input")
	ErrPlanLimit      = errors.New("service: plan limit reached")
	ErrNotMember      = errors.New("service: not a member of required channels")
	ErrCheckUnknown   = errors.New("service: membership check unknown") // fail-closed
	ErrAlreadyJoined  = errors.New("service: already joined")
	ErrCampaignClosed = errors.New("service: campaign not active")
	ErrBotAccount     = errors.New("service: bot accounts cannot enter")
	ErrSelfInvite     = errors.New("service: self invite")
	ErrConfirmNeeded  = errors.New("service: confirmation required")
)

// Deps وابستگی‌های سرویس؛ همه رابط‌اند و در تست mock می‌شوند.
type Deps struct {
	Store      store.Store
	Bus        platform.Bus        // می‌تواند nil باشد (بدون انتشار رویداد)
	Membership platform.Membership // الزامی؛ بدون آن شرکت fail-closed است
	Payments   platform.Payments   // فقط اشتراک ربات، از kit/payments
	Clock      platform.Clock
	// Seal/Unseal رمزکردن seed قبل از قرعه (در استقرار kit/secretbox).
	// پیش‌فرض محلی: XOR با کلید سرویس نیست؛ اگر تزریق نشود seed خام نگه داشته
	// نمی‌شود و انتشار کمپین خطا می‌دهد (fail-closed).
	Seal   func(plain []byte) ([]byte, error)
	Unseal func(sealed []byte) ([]byte, error)
}

type Service struct{ d Deps }

func New(d Deps) *Service {
	if d.Clock == nil {
		d.Clock = platform.RealClock{}
	}
	return &Service{d: d}
}

func (s *Service) now() time.Time { return s.d.Clock.Now() }

func newID(prefix string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return prefix + hex.EncodeToString(b)
}

func (s *Service) instance(id string) (*domain.Instance, error) {
	in, err := s.d.Store.Instance(id)
	if err != nil {
		return nil, ErrNotFound
	}
	return in, nil
}

func isOwnerOrAdmin(in *domain.Instance, userID int64) bool {
	if userID == in.OwnerID {
		return true
	}
	for _, a := range in.AdminIDs {
		if a == userID {
			return true
		}
	}
	return false
}

func (s *Service) publish(ctx context.Context, subject string, ev platform.Event) {
	if s.d.Bus == nil {
		return
	}
	ev.EventID = newID("ev_")
	ev.At = s.now()
	_ = s.d.Bus.Publish(ctx, subject, ev) // انتشار رویداد نباید عملیات اصلی را بشکند
}

func (s *Service) audit(instanceID string, actor int64, action, target, reason string) {
	s.d.Store.AppendAudit(&domain.AuditEntry{
		InstanceID: instanceID, ActorID: actor, Action: action, Target: target, Reason: reason, At: s.now(),
	})
}

// CreateCampaignInput ورودی ساخت کمپین (پیش‌نویس).
type CreateCampaignInput struct {
	Title, Description, PrizeText string
	WinnersCount                  int
	StartsAt, EndsAt              time.Time
	Timezone                      string
	Channels                      []domain.Channel
	BaseTickets, InvitePoints     int
	InviteCapPerUser              int
}

// CreateCampaign پیش‌نویس می‌سازد. سقف پلن و قابل‌چک‌بودن کانال‌ها همین‌جا اعمال می‌شود.
func (s *Service) CreateCampaign(ctx context.Context, instanceID string, actorID int64, in CreateCampaignInput) (*domain.Campaign, error) {
	inst, err := s.instance(instanceID)
	if err != nil {
		return nil, err
	}
	if !isOwnerOrAdmin(inst, actorID) {
		return nil, ErrForbidden
	}
	lim := domain.LimitsFor(inst.EffectivePlan(s.now()))
	if in.Title == "" || in.PrizeText == "" || in.WinnersCount < 1 || in.BaseTickets < 1 || in.InvitePoints < 0 {
		return nil, ErrInvalid
	}
	if !in.EndsAt.After(in.StartsAt) || !in.EndsAt.After(s.now()) {
		return nil, ErrInvalid
	}
	if len(in.Channels) == 0 || len(in.Channels) > lim.ChannelsPerCmp {
		return nil, fmt.Errorf("%w: channels", ErrPlanLimit)
	}
	if s.d.Membership == nil {
		return nil, ErrCheckUnknown
	}
	for _, ch := range in.Channels {
		if !s.d.Membership.Covers(ctx, ch.ChatID) {
			// چتی که هیچ‌کس نمی‌تواند عضويتش را چک کند رد می‌شود.
			return nil, fmt.Errorf("%w: channel %d not checkable", ErrInvalid, ch.ChatID)
		}
	}
	// شناسه کمپین زیرخط ندارد تا پارامتر start تلگرام بی‌ابهام پارس شود.
	c := &domain.Campaign{
		ID: newID("cmp"), InstanceID: instanceID, Title: in.Title, Description: in.Description,
		PrizeText: in.PrizeText, WinnersCount: in.WinnersCount, Status: domain.StatusDraft,
		StartsAt: in.StartsAt, EndsAt: in.EndsAt, Timezone: in.Timezone, Channels: in.Channels,
		BaseTickets: in.BaseTickets, InvitePoints: in.InvitePoints, InviteCapPerUser: in.InviteCapPerUser,
		CreatedBy: actorID, CreatedAt: s.now(),
	}
	if err := s.d.Store.PutCampaign(c); err != nil {
		return nil, err
	}
	s.audit(instanceID, actorID, "campaign.create", c.ID, "")
	return c, nil
}

// PublishCampaign کمپین را فعال می‌کند: seed ساخته، تعهدش منتشر و قواعد قفل می‌شوند.
// بعد از انتشار جایزه/تعداد برنده/کانال‌ها/امتیاز دعوت قابل تغییر نیست.
func (s *Service) PublishCampaign(ctx context.Context, instanceID, campaignID string, actorID int64) (*domain.Campaign, error) {
	inst, err := s.instance(instanceID)
	if err != nil {
		return nil, err
	}
	if !isOwnerOrAdmin(inst, actorID) {
		return nil, ErrForbidden
	}
	c, err := s.campaign(instanceID, campaignID)
	if err != nil {
		return nil, err
	}
	if c.Status != domain.StatusDraft {
		return nil, ErrInvalid
	}
	lim := domain.LimitsFor(inst.EffectivePlan(s.now()))
	active := 0
	for _, o := range s.d.Store.Campaigns(instanceID) {
		if o.Status == domain.StatusActive {
			active++
		}
	}
	if active >= lim.ActiveCampaigns {
		return nil, fmt.Errorf("%w: active campaigns", ErrPlanLimit)
	}
	if s.d.Seal == nil {
		return nil, errors.New("service: seed sealer not configured")
	}
	seed, err := draw.NewSeed()
	if err != nil {
		return nil, err
	}
	sealed, err := s.d.Seal(seed)
	if err != nil {
		return nil, err
	}
	c.SeedCommitment = draw.Commitment(seed)
	c.SeedSealed = sealed
	c.Status = domain.StatusActive
	c.PublishedAt = s.now()
	if err := s.d.Store.PutCampaign(c); err != nil {
		return nil, err
	}
	s.audit(instanceID, actorID, "campaign.publish", c.ID, "commitment="+c.SeedCommitment)
	s.publish(ctx, platform.SubjectCampaignPublished, platform.Event{InstanceID: instanceID, CampaignID: c.ID, TelegramID: actorID})
	return c, nil
}

// ExtendCampaign فقط یک بار و قبل از پایان، مهلت را تمدید می‌کند (با اعلان عمومی در لایه ربات).
func (s *Service) ExtendCampaign(instanceID, campaignID string, actorID int64, newEnd time.Time) (*domain.Campaign, error) {
	inst, err := s.instance(instanceID)
	if err != nil {
		return nil, err
	}
	if !isOwnerOrAdmin(inst, actorID) {
		return nil, ErrForbidden
	}
	c, err := s.campaign(instanceID, campaignID)
	if err != nil {
		return nil, err
	}
	if c.Status != domain.StatusActive || c.ExtendedOnce || !newEnd.After(c.EndsAt) || !s.now().Before(c.EndsAt) {
		return nil, ErrInvalid
	}
	c.EndsAt = newEnd
	c.ExtendedOnce = true
	if err := s.d.Store.PutCampaign(c); err != nil {
		return nil, err
	}
	s.audit(instanceID, actorID, "campaign.extend", c.ID, newEnd.String())
	return c, nil
}

// CancelCampaign عمل حساس است و تأیید صریح می‌خواهد.
func (s *Service) CancelCampaign(instanceID, campaignID string, actorID int64, confirmed bool, reason string) error {
	inst, err := s.instance(instanceID)
	if err != nil {
		return err
	}
	if !isOwnerOrAdmin(inst, actorID) {
		return ErrForbidden
	}
	if !confirmed {
		return ErrConfirmNeeded
	}
	c, err := s.campaign(instanceID, campaignID)
	if err != nil {
		return err
	}
	if c.Status == domain.StatusDrawn || c.Status == domain.StatusSettled {
		return ErrInvalid
	}
	c.Status = domain.StatusCancelled
	if err := s.d.Store.PutCampaign(c); err != nil {
		return err
	}
	s.audit(instanceID, actorID, "campaign.cancel", c.ID, reason)
	return nil
}

func (s *Service) campaign(instanceID, campaignID string) (*domain.Campaign, error) {
	c, err := s.d.Store.Campaign(instanceID, campaignID)
	if err != nil {
		return nil, ErrNotFound
	}
	return c, nil
}

// Campaign خواندن کمپین با جداسازی instance (برای پنل/ربات).
func (s *Service) Campaign(instanceID, campaignID string) (*domain.Campaign, error) {
	return s.campaign(instanceID, campaignID)
}

// Campaigns فهرست کمپین‌های همان instance.
func (s *Service) Campaigns(instanceID string) []*domain.Campaign {
	return s.d.Store.Campaigns(instanceID)
}

// checkMembership عضویت در همه کانال‌های شرطی را چک می‌کند؛ نامشخص = fail-closed.
func (s *Service) checkMembership(ctx context.Context, c *domain.Campaign, userID int64) error {
	if s.d.Membership == nil {
		return ErrCheckUnknown
	}
	for _, ch := range c.Channels {
		v, err := s.d.Membership.Check(ctx, ch.ChatID, userID)
		if err != nil || v == platform.VerdictUnknown {
			return ErrCheckUnknown
		}
		if v == platform.VerdictOut {
			return ErrNotMember
		}
	}
	return nil
}

// JoinInput ورودی شرکت کاربر.
type JoinInput struct {
	TelegramID     int64
	DisplayName    string
	IsBot          bool
	InviteCode     string // کد دعوت‌کننده اگر با لینک دعوت آمده
	AccountAgeDays int    // تخمین سن اکانت؛ -1 یعنی نامشخص
}

// JoinResult نتیجه شرکت موفق.
type JoinResult struct {
	Participant *domain.Participant
	InviteLink  string
}

// Join شرکت کاربر را ثبت می‌کند: چک عضویت، ضدتقلب پایه، بلیت پایه و امتیاز
// pending دعوت‌کننده. شرکت تکراری idempotent نیست؛ خطای روشن برمی‌گرداند تا
// دابل‌تپ امتیاز دوبل نسازد.
func (s *Service) Join(ctx context.Context, instanceID, campaignID string, in JoinInput) (*JoinResult, error) {
	inst, err := s.instance(instanceID)
	if err != nil {
		return nil, err
	}
	c, err := s.campaign(instanceID, campaignID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	if c.Status != domain.StatusActive || now.Before(c.StartsAt) || !now.Before(c.EndsAt) {
		return nil, ErrCampaignClosed
	}
	if in.IsBot {
		return nil, ErrBotAccount
	}
	if !inst.Settings.AllowAdminsJoin && isOwnerOrAdmin(inst, in.TelegramID) {
		return nil, ErrForbidden
	}
	if _, err := s.d.Store.Participant(instanceID, campaignID, in.TelegramID); err == nil {
		return nil, ErrAlreadyJoined
	}
	lim := domain.LimitsFor(inst.EffectivePlan(now))
	if len(s.d.Store.Participants(instanceID, campaignID)) >= lim.ParticipantsPerCmp {
		return nil, fmt.Errorf("%w: participants", ErrPlanLimit)
	}
	// دعوت‌کننده فقط داخل همان instance و همان کمپین معنا دارد.
	var inviter *domain.Participant
	if in.InviteCode != "" {
		p, err := s.d.Store.ParticipantByCode(instanceID, campaignID, in.InviteCode)
		if err == nil {
			inviter = p
		}
	}
	if inviter != nil && inviter.TelegramID == in.TelegramID {
		return nil, ErrSelfInvite
	}
	if err := s.checkMembership(ctx, c, in.TelegramID); err != nil {
		return nil, err
	}
	p := &domain.Participant{
		InstanceID: instanceID, CampaignID: campaignID, TelegramID: in.TelegramID,
		DisplayName: in.DisplayName, InviteCode: newID(""), JoinedAt: now, Status: "active",
	}
	if inviter != nil {
		p.InvitedBy = inviter.TelegramID
	}
	p.RiskScore = riskScore(in, inviter)
	if err := s.d.Store.PutParticipant(p); err != nil {
		return nil, err
	}
	// بلیت پایه قطعی است.
	_ = s.d.Store.AppendPoint(&domain.PointEvent{
		ID: newID("pt_"), InstanceID: instanceID, CampaignID: campaignID, TelegramID: in.TelegramID,
		Kind: domain.PointBase, Points: c.BaseTickets, Status: domain.PointConfirmed, CreatedAt: now,
	})
	if inviter != nil && c.InvitePoints > 0 {
		s.creditInvite(ctx, inst, c, inviter, p, now)
	}
	s.flagRiskyJoin(inst, c, p, in)
	s.publish(ctx, platform.SubjectParticipantJoined, platform.Event{
		InstanceID: instanceID, CampaignID: campaignID, TelegramID: in.TelegramID, InvitedBy: p.InvitedBy,
	})
	return &JoinResult{Participant: p, InviteLink: InviteLink(inst.BotUsername, campaignID, p.InviteCode)}, nil
}

// InviteLink لینک دعوت اختصاصی است؛ پارامتر start زیر 64 کاراکتر و بدون داده شخصی.
func InviteLink(botUsername, campaignID, code string) string {
	return fmt.Sprintf("https://t.me/%s?start=g_%s_%s", botUsername, campaignID, code)
}

// creditInvite امتیاز دعوت را pending می‌نشاند؛ قطعی‌شدن با ماندگاری است.
func (s *Service) creditInvite(ctx context.Context, inst *domain.Instance, c *domain.Campaign, inviter, invitee *domain.Participant, now time.Time) {
	// سقف امتیاز دعوت هر نفر و سقف ساعتی ضد فارم.
	confirmed, pending := s.score(c.InstanceID, c.ID, inviter.TelegramID)
	_ = confirmed
	if c.InviteCapPerUser > 0 && pending+confirmed-c.BaseTickets >= c.InviteCapPerUser {
		return
	}
	if s.invitesInLastHour(c, inviter.TelegramID, now) >= 30 {
		s.flag(c, inviter.TelegramID, "invite_farm_rate", "بیش از 30 دعوت موفق در یک ساعت", "high")
		return
	}
	ev := &domain.PointEvent{
		ID: newID("pt_"), InstanceID: c.InstanceID, CampaignID: c.ID, TelegramID: inviter.TelegramID,
		Kind: domain.PointInvite, Points: c.InvitePoints, RefID: invitee.TelegramID,
		Status:      domain.PointPending,
		ConfirmAt:   now.Add(time.Duration(inst.Settings.RetentionHours) * time.Hour),
		RevokeUntil: now.Add(time.Duration(inst.Settings.RevokeWindowHours) * time.Hour),
		CreatedAt:   now,
	}
	// حلقه دعوت (A→B→…→A): امتیاز pending می‌ماند و پرچم بازبینی می‌خورد.
	if s.inviteCycle(c, inviter.TelegramID, invitee.TelegramID) {
		ev.Reason = "invite_cycle_hold"
		s.flag(c, inviter.TelegramID, "invite_cycle", "حلقه دعوت متقابل شناسایی شد", "medium")
	}
	_ = s.d.Store.AppendPoint(ev)
}

func (s *Service) invitesInLastHour(c *domain.Campaign, inviterID int64, now time.Time) int {
	n := 0
	for _, e := range s.d.Store.Points(c.InstanceID, c.ID) {
		if e.Kind == domain.PointInvite && e.TelegramID == inviterID && e.CreatedAt.After(now.Add(-time.Hour)) {
			n++
		}
	}
	return n
}

// inviteCycle زنجیره دعوت‌کننده‌ها را بالا می‌رود؛ اگر به دعوت‌شده رسید حلقه است.
func (s *Service) inviteCycle(c *domain.Campaign, inviterID, inviteeID int64) bool {
	cur := inviterID
	for depth := 0; depth < 64 && cur != 0; depth++ {
		if cur == inviteeID {
			return true
		}
		p, err := s.d.Store.Participant(c.InstanceID, c.ID, cur)
		if err != nil {
			return false
		}
		cur = p.InvitedBy
	}
	return false
}

// score امتیاز قطعی و در انتظار یک نفر را از دفتر می‌خواند.
func (s *Service) score(instanceID, campaignID string, telegramID int64) (confirmed, pending int) {
	for _, e := range s.d.Store.Points(instanceID, campaignID) {
		if e.TelegramID != telegramID {
			continue
		}
		switch e.Status {
		case domain.PointConfirmed:
			confirmed += e.Points
		case domain.PointPending:
			pending += e.Points
		}
	}
	return confirmed, pending
}

// Score امتیاز قطعی/در انتظار و رتبه کاربر.
func (s *Service) Score(instanceID, campaignID string, telegramID int64) (confirmed, pending, rank, total int) {
	board := s.Leaderboard(instanceID, campaignID)
	total = len(board)
	for i, row := range board {
		if row.TelegramID == telegramID {
			rank = i + 1
			confirmed, pending = row.Confirmed, row.Pending
			return
		}
	}
	confirmed, pending = s.score(instanceID, campaignID, telegramID)
	return confirmed, pending, 0, total
}

// BoardRow یک ردیف لیدربورد.
type BoardRow struct {
	TelegramID  int64
	DisplayName string
	Confirmed   int
	Pending     int
}

// Leaderboard رتبه‌بندی بر اساس امتیاز قطعی (pending جدا نمایش داده می‌شود).
func (s *Service) Leaderboard(instanceID, campaignID string) []BoardRow {
	parts := s.d.Store.Participants(instanceID, campaignID)
	rows := make([]BoardRow, 0, len(parts))
	for _, p := range parts {
		if p.Status != "active" {
			continue
		}
		conf, pend := s.score(instanceID, campaignID, p.TelegramID)
		rows = append(rows, BoardRow{TelegramID: p.TelegramID, DisplayName: p.DisplayName, Confirmed: conf, Pending: pend})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Confirmed != rows[j].Confirmed {
			return rows[i].Confirmed > rows[j].Confirmed
		}
		return rows[i].TelegramID < rows[j].TelegramID
	})
	return rows
}

// Participants فهرست شرکت‌کننده‌های همان instance/کمپین (پنل).
func (s *Service) Participants(instanceID, campaignID string) []*domain.Participant {
	return s.d.Store.Participants(instanceID, campaignID)
}

// StartSubscription خرید اشتراک را فقط از ماژول پرداخت مشترک باز می‌کند.
func (s *Service) StartSubscription(ctx context.Context, instanceID string, actorID int64, plan domain.Plan, months int) (string, error) {
	inst, err := s.instance(instanceID)
	if err != nil {
		return "", err
	}
	if actorID != inst.OwnerID {
		return "", ErrForbidden
	}
	if months < 1 || months > 24 || (plan != domain.PlanPro && plan != domain.PlanBusiness) {
		return "", ErrInvalid
	}
	if s.d.Payments == nil {
		return "", errors.New("service: payments module not wired")
	}
	return s.d.Payments.StartSubscription(ctx, instanceID, actorID, string(plan), months)
}
