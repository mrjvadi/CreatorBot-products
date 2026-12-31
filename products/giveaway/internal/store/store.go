// Package store لایه داده است. هر متد instance_id می‌گیرد و هیچ کوئری بدون آن
// وجود ندارد؛ جداسازی مشتری در همین لایه اعمال می‌شود (در Postgres با RLS،
// اینجا در پیاده‌سازی حافظه‌ای). اسکیمای Postgres در migrations/schema.sql است.
package store

import (
	"errors"

	"github.com/mrjvadi/products/giveaway/internal/domain"
)

var (
	ErrNotFound = errors.New("store: not found")
	ErrExists   = errors.New("store: already exists")
)

// Store قرارداد ذخیره‌سازی محصول.
type Store interface {
	PutInstance(in *domain.Instance) error
	Instance(id string) (*domain.Instance, error)

	PutCampaign(c *domain.Campaign) error
	Campaign(instanceID, campaignID string) (*domain.Campaign, error)
	Campaigns(instanceID string) []*domain.Campaign
	AllActiveCampaigns() []*domain.Campaign // برای Tick زمان‌بندی؛ خروجی هنوز instance دارد

	PutParticipant(p *domain.Participant) error // یکتا روی (instance, campaign, telegram)
	Participant(instanceID, campaignID string, telegramID int64) (*domain.Participant, error)
	ParticipantByCode(instanceID, campaignID, code string) (*domain.Participant, error)
	Participants(instanceID, campaignID string) []*domain.Participant

	AppendPoint(e *domain.PointEvent) error
	UpdatePoint(e *domain.PointEvent) error
	Points(instanceID, campaignID string) []*domain.PointEvent

	PutDraw(d *domain.DrawResult) error
	Draw(instanceID, campaignID string) (*domain.DrawResult, error)

	PutClaim(c *domain.Claim) error
	Claims(instanceID, campaignID string) []*domain.Claim

	AppendFlag(f *domain.FraudFlag) error
	UpdateFlag(f *domain.FraudFlag) error
	Flags(instanceID, campaignID string) []*domain.FraudFlag

	AppendAudit(a *domain.AuditEntry)
	Audit(instanceID string) []*domain.AuditEntry
}
