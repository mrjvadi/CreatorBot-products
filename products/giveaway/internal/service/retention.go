package service

import (
	"context"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/mrjvadi/products/giveaway/internal/domain"
	"github.com/mrjvadi/products/giveaway/internal/draw"
	"github.com/mrjvadi/products/giveaway/internal/platform"
)

// Tick کارهای زمان‌بندی‌شده را انجام می‌دهد و دوره‌ای صدا زده می‌شود:
// چک‌پوینت ماندگاری امتیازهای دعوت، بستن و قرعه کمپین‌های تمام‌شده،
// انقضای ادعای جایزه و جایگزینی برنده. همه‌چیز fail-closed است:
// چک عضویت نامشخص یعنی امتیاز قطعی نمی‌شود و برنده واجد نمی‌شود.
func (s *Service) Tick(ctx context.Context) {
	now := s.now()
	for _, c := range s.d.Store.AllActiveCampaigns() {
		s.retentionPass(ctx, c, now)
		if c.Status == domain.StatusActive && !now.Before(c.EndsAt) {
			_, _ = s.CloseAndDraw(ctx, c.InstanceID, c.ID, 0) // actor=0 یعنی سیستم
		}
		if c.Status == domain.StatusDrawn {
			s.claimExpiryPass(ctx, c, now)
		}
	}
}

// retentionPass امتیازهای pending را در چک‌پوینت قطعی یا با خروج دعوت‌شده باطل می‌کند.
// پیش‌فرض: قطعی‌شدن در 72 ساعت، ابطال تا 168 ساعت (قابل تنظیم در Settings).
func (s *Service) retentionPass(ctx context.Context, c *domain.Campaign, now time.Time) {
	for _, e := range s.d.Store.Points(c.InstanceID, c.ID) {
		if e.Kind != domain.PointInvite || e.Status == domain.PointRevoked {
			continue
		}
		invitee, err := s.d.Store.Participant(c.InstanceID, c.ID, e.RefID)
		if err != nil || invitee.Status != "active" {
			s.revokeInvite(ctx, c, e, "invitee_disqualified")
			continue
		}
		// در پنجره ابطال، خروج دعوت‌شده امتیاز را باطل می‌کند (حتی بعد از قطعی‌شدن).
		if now.Before(e.RevokeUntil) {
			if err := s.checkMembership(ctx, c, e.RefID); err == ErrNotMember {
				s.revokeInvite(ctx, c, e, "invitee_left")
				continue
			}
		}
		if e.Status == domain.PointPending && !now.Before(e.ConfirmAt) && e.Reason != "invite_cycle_hold" {
			if err := s.checkMembership(ctx, c, e.RefID); err == nil {
				e.Status = domain.PointConfirmed
				_ = s.d.Store.UpdatePoint(e)
				s.publish(ctx, platform.SubjectInviteConfirmed, platform.Event{
					InstanceID: c.InstanceID, CampaignID: c.ID, TelegramID: e.TelegramID, InvitedBy: e.RefID,
				})
			}
			// نامشخص/خارج: قطعی نمی‌شود؛ خروج قطعی بالا باطلش کرده است.
		}
	}
}

func (s *Service) revokeInvite(ctx context.Context, c *domain.Campaign, e *domain.PointEvent, reason string) {
	if e.Status == domain.PointRevoked {
		return
	}
	e.Status = domain.PointRevoked
	e.Reason = reason
	_ = s.d.Store.UpdatePoint(e)
	s.publish(ctx, platform.SubjectInviteRevoked, platform.Event{
		InstanceID: c.InstanceID, CampaignID: c.ID, TelegramID: e.TelegramID, InvitedBy: e.RefID,
	})
}

// CloseAndDraw کمپین را می‌بندد و قرعه قابل ممیزی را اجرا می‌کند:
// چک نهایی عضویت همه، فریز اسنپ‌شات و انتشار هش آن، انتخاب برنده و جایگزین‌ها،
// افشای seed و ساخت ادعاهای جایزه با مهلت. actor=0 یعنی بستن خودکار سیستم.
func (s *Service) CloseAndDraw(ctx context.Context, instanceID, campaignID string, actorID int64) (*domain.DrawResult, error) {
	inst, err := s.instance(instanceID)
	if err != nil {
		return nil, err
	}
	if actorID != 0 && !isOwnerOrAdmin(inst, actorID) {
		return nil, ErrForbidden
	}
	c, err := s.campaign(instanceID, campaignID)
	if err != nil {
		return nil, err
	}
	if c.Status != domain.StatusActive {
		return nil, ErrInvalid
	}
	if s.d.Unseal == nil {
		return nil, fmt.Errorf("service: seed unsealer not configured")
	}
	now := s.now()
	// چک نهایی: خروج از کانال شرطی = تعلیق بلیت‌ها. نامشخص هم واجد نمی‌کند.
	for _, p := range s.d.Store.Participants(instanceID, campaignID) {
		if p.Status != "active" {
			continue
		}
		if err := s.checkMembership(ctx, c, p.TelegramID); err != nil {
			p.Status = "suspended"
			_ = s.d.Store.PutParticipant(p)
			if err == ErrCheckUnknown {
				s.flag(c, p.TelegramID, "final_check_unknown", "چک نهایی عضویت نامشخص بود؛ از قرعه کنار گذاشته شد", "low")
			}
		}
	}
	// کمپین کوتاه‌تر از پنجره ماندگاری: چک نهایی جای چک‌پوینت را می‌گیرد و
	// امتیاز pending دعوتِ هنوز-عضو قطعی می‌شود؛ پنجره ابطال بعد از قرعه ادامه دارد.
	for _, e := range s.d.Store.Points(instanceID, campaignID) {
		if e.Kind == domain.PointInvite && e.Status == domain.PointPending && e.Reason != "invite_cycle_hold" {
			if p, err := s.d.Store.Participant(instanceID, campaignID, e.RefID); err == nil && p.Status == "active" {
				e.Status = domain.PointConfirmed
				_ = s.d.Store.UpdatePoint(e)
			} else {
				s.revokeInvite(ctx, c, e, "invitee_not_eligible_at_close")
			}
		}
	}
	var entries []domain.SnapshotEntry
	for _, p := range s.d.Store.Participants(instanceID, campaignID) {
		if p.Status != "active" {
			continue
		}
		conf, _ := s.score(instanceID, campaignID, p.TelegramID)
		if conf > 0 {
			entries = append(entries, domain.SnapshotEntry{TelegramID: p.TelegramID, Tickets: conf})
		}
	}
	if len(entries) == 0 {
		c.Status = domain.StatusSettled
		_ = s.d.Store.PutCampaign(c)
		s.audit(instanceID, actorID, "campaign.close_empty", c.ID, "")
		s.publish(ctx, platform.SubjectCampaignClosed, platform.Event{InstanceID: instanceID, CampaignID: c.ID})
		return nil, ErrInvalid
	}
	winnersCount := c.WinnersCount
	if winnersCount > len(entries) {
		winnersCount = len(entries)
	}
	alternates := winnersCount
	if winnersCount+alternates > len(entries) {
		alternates = len(entries) - winnersCount
	}
	seed, err := s.d.Unseal(c.SeedSealed)
	if err != nil {
		return nil, err
	}
	picked, err := draw.Draw(seed, entries, winnersCount+alternates)
	if err != nil {
		return nil, err
	}
	res := &domain.DrawResult{
		InstanceID: instanceID, CampaignID: campaignID, Snapshot: entries,
		SnapshotHash: draw.SnapshotHash(entries), Commitment: c.SeedCommitment,
		SeedRevealed: hex.EncodeToString(seed),
		Winners:      picked[:winnersCount], Alternates: picked[winnersCount:],
		DrawnAt: now,
	}
	c.SnapshotHash = res.SnapshotHash
	c.Status = domain.StatusDrawn
	if err := s.d.Store.PutDraw(res); err != nil {
		return nil, err
	}
	if err := s.d.Store.PutCampaign(c); err != nil {
		return nil, err
	}
	deadline := now.Add(time.Duration(inst.Settings.ClaimWindowHours) * time.Hour)
	for i, w := range res.Winners {
		_ = s.d.Store.PutClaim(&domain.Claim{
			InstanceID: instanceID, CampaignID: campaignID, TelegramID: w, Rank: i + 1,
			Status: "pending", Deadline: deadline,
		})
	}
	s.audit(instanceID, actorID, "campaign.draw", c.ID, "snapshot="+res.SnapshotHash)
	s.publish(ctx, platform.SubjectCampaignClosed, platform.Event{InstanceID: instanceID, CampaignID: c.ID})
	s.publish(ctx, platform.SubjectCampaignDrawn, platform.Event{InstanceID: instanceID, CampaignID: c.ID})
	return res, nil
}

// DrawResult بسته ممیزی کمپین را برمی‌گرداند (بعد از قرعه عمومی است).
func (s *Service) DrawResult(instanceID, campaignID string) (*domain.DrawResult, error) {
	d, err := s.d.Store.Draw(instanceID, campaignID)
	if err != nil {
		return nil, ErrNotFound
	}
	return d, nil
}

// ClaimPrize ادعای جایزه توسط برنده؛ موقع ادعا باید هنوز عضو کانال‌های شرطی باشد.
func (s *Service) ClaimPrize(ctx context.Context, instanceID, campaignID string, telegramID int64) (*domain.Claim, error) {
	c, err := s.campaign(instanceID, campaignID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	for _, cl := range s.d.Store.Claims(instanceID, campaignID) {
		if cl.TelegramID != telegramID || cl.Status != "pending" {
			continue
		}
		if now.After(cl.Deadline) {
			return nil, ErrCampaignClosed
		}
		if err := s.checkMembership(ctx, c, telegramID); err != nil {
			return nil, err // نامشخص هم fail-closed است
		}
		cl.Status = "claimed"
		cl.ClaimedAt = now
		_ = s.d.Store.PutClaim(cl)
		s.audit(instanceID, telegramID, "prize.claim", campaignID, "")
		s.publish(ctx, platform.SubjectPrizeClaimed, platform.Event{InstanceID: instanceID, CampaignID: campaignID, TelegramID: telegramID})
		return cl, nil
	}
	return nil, ErrNotFound
}

// MarkDelivered ثبت تحویل دستی جایزه توسط برگزارکننده (عمل حساس، با تأیید).
// پول جایزه از پلتفرم رد نمی‌شود؛ این فقط ثبت وضعیت است.
func (s *Service) MarkDelivered(ctx context.Context, instanceID, campaignID string, actorID int64, rank int, confirmed bool) error {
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
	for _, cl := range s.d.Store.Claims(instanceID, campaignID) {
		if cl.Rank == rank && cl.Status == "claimed" {
			cl.Status = "delivered"
			cl.DeliveredAt = s.now()
			_ = s.d.Store.PutClaim(cl)
			s.audit(instanceID, actorID, "prize.delivered", campaignID, fmt.Sprintf("rank=%d winner=%d", rank, cl.TelegramID))
			s.publish(ctx, platform.SubjectPrizeDelivered, platform.Event{InstanceID: instanceID, CampaignID: campaignID, TelegramID: cl.TelegramID})
			s.maybeSettle(instanceID, campaignID)
			return nil
		}
	}
	return ErrNotFound
}

// claimExpiryPass ادعای منقضی را با جایگزینِ ازپیش‌انتخاب‌شده عوض می‌کند.
func (s *Service) claimExpiryPass(ctx context.Context, c *domain.Campaign, now time.Time) {
	inst, err := s.instance(c.InstanceID)
	if err != nil {
		return
	}
	drawRes, err := s.d.Store.Draw(c.InstanceID, c.ID)
	if err != nil {
		return
	}
	used := map[int64]bool{}
	for _, cl := range s.d.Store.Claims(c.InstanceID, c.ID) {
		used[cl.TelegramID] = true
	}
	for _, cl := range s.d.Store.Claims(c.InstanceID, c.ID) {
		if cl.Status != "pending" || now.Before(cl.Deadline) {
			continue
		}
		cl.Status = "expired"
		_ = s.d.Store.PutClaim(cl)
		s.audit(c.InstanceID, 0, "prize.expired", c.ID, fmt.Sprintf("rank=%d winner=%d", cl.Rank, cl.TelegramID))
		s.publish(ctx, platform.SubjectPrizeExpired, platform.Event{InstanceID: c.InstanceID, CampaignID: c.ID, TelegramID: cl.TelegramID})
		for _, alt := range drawRes.Alternates {
			if used[alt] {
				continue
			}
			used[alt] = true
			_ = s.d.Store.PutClaim(&domain.Claim{
				InstanceID: c.InstanceID, CampaignID: c.ID, TelegramID: alt, Rank: cl.Rank,
				Status:   "pending",
				Deadline: now.Add(time.Duration(inst.Settings.ClaimWindowHours) * time.Hour),
			})
			s.audit(c.InstanceID, 0, "prize.replaced", c.ID, fmt.Sprintf("rank=%d alternate=%d", cl.Rank, alt))
			break
		}
	}
	s.maybeSettle(c.InstanceID, c.ID)
}

func (s *Service) maybeSettle(instanceID, campaignID string) {
	for _, cl := range s.d.Store.Claims(instanceID, campaignID) {
		if cl.Status == "pending" || cl.Status == "claimed" {
			return
		}
	}
	if c, err := s.campaign(instanceID, campaignID); err == nil && c.Status == domain.StatusDrawn {
		c.Status = domain.StatusSettled
		_ = s.d.Store.PutCampaign(c)
	}
}

// Claims ادعاهای جایزه کمپین (پنل).
func (s *Service) Claims(instanceID, campaignID string) []*domain.Claim {
	return s.d.Store.Claims(instanceID, campaignID)
}
