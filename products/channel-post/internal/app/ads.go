package app

import (
	"context"

	"github.com/mrjvadi/products/channel-post/internal/bus"
	"github.com/mrjvadi/products/channel-post/internal/domain"
)

// buttonsWithAds returns the post's buttons plus the platform ad button
// when one applies:
//   - Free plan: the ad is mandatory, there is no opt-out anywhere (UI or
//     API), and no "mandatory ads" label is shown to the owner. If the ad
//     network cannot be asked, an error is returned so delivery waits
//     instead of posting ad-free.
//   - Paid plan: only an owner-approved, running placement for this
//     channel is attached. Nothing is attached without approval.
//
// No money moves here: no escrow, settlement, revenue share or commission
// is implemented in this product (income = subscription; see README).
func (s *Service) buttonsWithAds(ctx context.Context, instanceID string, ch domain.Channel, content domain.Content) ([][]domain.Button, error) {
	rows := append([][]domain.Button(nil), content.Buttons...)
	if s.Plan(ctx, instanceID) == domain.PlanFree {
		text, url, ok, err := s.Ads.ActiveAd(ctx, instanceID)
		if err != nil {
			return nil, err
		}
		if ok {
			rows = append(rows, []domain.Button{{Text: text, Kind: domain.ButtonAd, URL: url}})
		}
		return rows, nil
	}
	if !ch.AdsOptIn {
		return rows, nil
	}
	for _, a := range s.Store.AdPlacements(instanceID) {
		if a.ChannelID == ch.ID && a.State == "running" {
			rows = append(rows, []domain.Button{{Text: a.ButtonText, Kind: domain.ButtonAd, URL: a.ButtonURL}})
			break
		}
	}
	return rows, nil
}

// ProposeAd records a campaign proposal from the ad network (paid plans).
// On the free plan proposals are meaningless — ads are mandatory — so they
// are refused server-side, not merely hidden in the UI.
func (s *Service) ProposeAd(ctx context.Context, instanceID, campaignID, channelID, text, url string) (domain.AdPlacement, error) {
	if s.Plan(ctx, instanceID) == domain.PlanFree {
		return domain.AdPlacement{}, ErrForbidden
	}
	if _, err := s.Store.Channel(instanceID, channelID); err != nil {
		return domain.AdPlacement{}, err
	}
	if text == "" || !safeURL(url) {
		return domain.AdPlacement{}, ErrInvalid
	}
	a := domain.AdPlacement{ID: s.Store.NextID(instanceID, "ad"), InstanceID: instanceID,
		CampaignID: campaignID, ChannelID: channelID, Kind: "button",
		ButtonText: text, ButtonURL: url, State: "proposed", CreatedAt: s.now()}
	return a, s.Store.PutAdPlacement(a)
}

// DecideAd approves or rejects a proposed placement. Requires the ads
// permission specifically; the decision is audited and reported to the
// ad network over NATS.
func (s *Service) DecideAd(ctx context.Context, instanceID string, actorID int64, placementID string, approve bool) (domain.AdPlacement, error) {
	if _, err := s.Actor(instanceID, actorID, domain.PermAds); err != nil {
		return domain.AdPlacement{}, err
	}
	a, err := s.Store.AdPlacement(instanceID, placementID)
	if err != nil {
		return domain.AdPlacement{}, err
	}
	if a.State != "proposed" {
		return domain.AdPlacement{}, ErrInvalid
	}
	now := s.now()
	a.DecidedBy, a.DecidedAt = actorID, &now
	if approve {
		a.State = "running"
	} else {
		a.State = "rejected"
	}
	if err := s.Store.PutAdPlacement(a); err != nil {
		return domain.AdPlacement{}, err
	}
	s.audit(instanceID, actorID, "ad.decide", a.ID)
	s.event(ctx, bus.SubjectAdDecided, instanceID, map[string]any{
		"campaign_id": a.CampaignID, "approved": approve, "decided_by": actorID})
	return a, nil
}
