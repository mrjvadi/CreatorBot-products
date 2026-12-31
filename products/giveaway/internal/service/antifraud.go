package service

import (
	"context"

	"github.com/mrjvadi/products/giveaway/internal/domain"
)

// ضدتقلب پایه اما جدی:
//   - دعوت خودی و حلقه‌ای (در Join/creditInvite)
//   - اکانت ربات اصلاً شرکت داده نمی‌شود؛ حساب تکراری امتیاز دوبل نمی‌سازد
//   - اکانت خیلی تازه + شرکت فوری = امتیاز ریسک و پرچم بازبینی (نه حذف خودکار)
//   - خروج از کانال شرطی قبل از ماندگاری = ابطال امتیاز دعوت
//   - سقف امتیاز دعوت و سقف ساعتی دعوت ضد فارم
// حذف خودکار فقط برای موارد قطعی است؛ بقیه صف بازبینی انسانی در پنل می‌رود.

// riskScore امتیاز ریسک ساده و شفاف است؛ سیگنال ضعیف به‌تنهایی دلیل حذف نیست.
func riskScore(in JoinInput, inviter *domain.Participant) int {
	score := 0
	if in.AccountAgeDays >= 0 && in.AccountAgeDays < 7 {
		score += 40
	} else if in.AccountAgeDays >= 0 && in.AccountAgeDays < 30 {
		score += 15
	}
	if in.DisplayName == "" {
		score += 10
	}
	if inviter != nil && inviter.RiskScore >= 50 {
		score += 20
	}
	return score
}

func (s *Service) flagRiskyJoin(inst *domain.Instance, c *domain.Campaign, p *domain.Participant, in JoinInput) {
	if p.RiskScore >= 50 {
		s.flag(c, p.TelegramID, "risky_account", "اکانت تازه/پروفایل خالی با امتیاز ریسک بالا", "medium")
	}
}

func (s *Service) flag(c *domain.Campaign, telegramID int64, rule, detail, severity string) {
	_ = s.d.Store.AppendFlag(&domain.FraudFlag{
		ID: newID("flg_"), InstanceID: c.InstanceID, CampaignID: c.ID, TelegramID: telegramID,
		Rule: rule, Detail: detail, Severity: severity, Status: "open", CreatedAt: s.now(),
	})
}

// Flags صف بازبینی تقلب همان instance.
func (s *Service) Flags(instanceID, campaignID string) []*domain.FraudFlag {
	return s.d.Store.Flags(instanceID, campaignID)
}

// Disqualify حذف شرکت‌کننده متقلب با دلیل و تأیید؛ امتیازهای pending او باطل
// می‌شوند و همه‌چیز در audit log ثبت می‌شود.
func (s *Service) Disqualify(ctx context.Context, instanceID, campaignID string, actorID, telegramID int64, confirmed bool, reason string) error {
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
	if reason == "" {
		return ErrInvalid
	}
	p, err := s.d.Store.Participant(instanceID, campaignID, telegramID)
	if err != nil {
		return ErrNotFound
	}
	p.Status = "disqualified"
	_ = s.d.Store.PutParticipant(p)
	c, _ := s.campaign(instanceID, campaignID)
	for _, e := range s.d.Store.Points(instanceID, campaignID) {
		if e.TelegramID == telegramID && e.Status == domain.PointPending {
			s.revokeInvite(ctx, c, e, "disqualified")
		}
		// امتیازی که دیگران از دعوت این فرد گرفته‌اند هم باطل می‌شود.
		if e.RefID == telegramID && e.Kind == domain.PointInvite && e.Status != domain.PointRevoked {
			s.revokeInvite(ctx, c, e, "invitee_disqualified")
		}
	}
	s.audit(instanceID, actorID, "participant.disqualify", campaignID, reason)
	return nil
}

// ReviewFlag پرچم را رد یا اقدام‌شده علامت می‌زند (بازبینی انسانی پنل).
func (s *Service) ReviewFlag(instanceID, flagID string, actorID int64, action string) error {
	inst, err := s.instance(instanceID)
	if err != nil {
		return err
	}
	if !isOwnerOrAdmin(inst, actorID) {
		return ErrForbidden
	}
	if action != "dismissed" && action != "actioned" {
		return ErrInvalid
	}
	for _, f := range s.d.Store.Flags(instanceID, "") {
		if f.ID == flagID {
			f.Status = action
			f.ReviewedBy = actorID
			_ = s.d.Store.UpdateFlag(f)
			s.audit(instanceID, actorID, "flag.review", flagID, action)
			return nil
		}
	}
	return ErrNotFound
}

// OnFraudDetected مصرف رویداد fraud.detected پلتفرم است: تعلیق شرکت‌کننده و
// ابطال امتیازهای pending او قبل از قرعه.
func (s *Service) OnFraudDetected(ctx context.Context, instanceID string, telegramID int64) {
	for _, c := range s.d.Store.Campaigns(instanceID) {
		if c.Status != domain.StatusActive {
			continue
		}
		p, err := s.d.Store.Participant(instanceID, c.ID, telegramID)
		if err != nil {
			continue
		}
		p.Status = "suspended"
		_ = s.d.Store.PutParticipant(p)
		for _, e := range s.d.Store.Points(instanceID, c.ID) {
			if e.TelegramID == telegramID && e.Status == domain.PointPending {
				s.revokeInvite(ctx, c, e, "fraud_detected")
			}
		}
		s.flag(c, telegramID, "fraud_detected", "سیگنال fraud-engine پلتفرم", "high")
		s.audit(instanceID, 0, "participant.suspend_fraud", c.ID, "")
	}
}
