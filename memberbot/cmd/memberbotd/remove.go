package main

import (
	"context"
	"slices"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"

	"github.com/mrjvadi/memberbot/internal/pool"
)

// risk is what only the bot covers, and the chats that would be left without.
func (m *manager) risk(ctx context.Context, b *pool.Bot, campaigns []int64) (memberv1.PoolRisk, []int64, error) {
	risk := memberv1.PoolRisk{CampaignChats: []int64{}}
	demand, err := m.db.DemandSince(ctx, time.Now().Add(-demandWindow), demandRows)
	if err != nil {
		return risk, nil, err
	}
	chats := slices.Clone(campaigns)
	locked := map[int64]bool{}
	for _, d := range demand {
		chats = append(chats, d.Chat)
		if d.Caller != adsCaller {
			locked[d.Chat] = true
		}
	}
	probe, cancel := context.WithTimeout(ctx, probeBudget)
	defer cancel()
	only, unchecked := m.r.pool.OnlyCoveredBy(probe, b, chats)
	risk.Chats, risk.Unchecked = len(only), unchecked
	for _, chat := range only {
		if slices.Contains(campaigns, chat) {
			risk.CampaignChats = append(risk.CampaignChats, chat)
		}
		if locked[chat] {
			risk.LockChats++
		}
	}
	if _, agent := m.r.entry(b); agent != nil {
		risk.PublisherChannels = len(agent.Channels())
	}
	return risk, only, nil
}

// Preview says what removing a bot would lose.
func (m *manager) Preview(ctx context.Context, req memberv1.PoolRemoveRequest) (memberv1.PoolPreviewReply, error) {
	var none memberv1.PoolPreviewReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	b, err := m.added(req.BotID)
	if err != nil {
		return none, err
	}
	risk, _, err := m.risk(ctx, b, req.CampaignChats)
	if err != nil {
		return none, err
	}
	return memberv1.PoolPreviewReply{Bot: m.r.pool.Row(b), Risk: risk}, nil
}

// Remove takes an added bot out and wipes its token. A bot that alone covers
// something goes only when the request confirms it.
func (m *manager) Remove(ctx context.Context, req memberv1.PoolRemoveRequest) (memberv1.PoolActionReply, error) {
	var none memberv1.PoolActionReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := m.added(req.BotID)
	if err != nil {
		return none, err
	}
	risk, only, err := m.risk(ctx, b, req.CampaignChats)
	if err != nil {
		return none, err
	}
	if risk.Any() && !req.Confirm {
		return none, errorsv1.New(errorsv1.CodeFailedPrecondition, "removing that bot leaves chats uncovered").WithReason(memberv1.ReasonCoversChats)
	}
	row := m.r.pool.Row(b)
	if err := m.db.Remove(ctx, req.Actor, req.BotID); err != nil {
		return none, err
	}
	m.r.stop(ctx, b)
	m.r.pool.Remove(ctx, b, only)
	m.r.forgetRole(req.BotID)
	m.log.Info("a bot was removed from the pool", "bot_id", req.BotID, "actor", req.Actor, "uncovered", len(only))
	return memberv1.PoolActionReply{Bot: row}, nil
}
