// Package attribution is how the promo bot learns which ad brought which
// person: it asks the paired ممبر for a named invite link per (ad, bot) (B4),
// counts joins per link every few minutes (B5) and ends an ad exactly once
// when it reaches its join cap. It is background work: a ممبر that is down
// delays the counting and never touches the plan the bots pull.
package attribution

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/fleet"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// maxInvitesPerPass bounds one pass, so a big fleet is covered over a few
// passes instead of one long one.
const maxInvitesPerPass = 60

// statsLookback is how many days back each poll asks. Counts are absolute per
// day, so asking again changes nothing; it only repairs a missed poll.
const statsLookback = 3

// Store is what the service needs; *store.Store implements it.
type Store interface {
	Ads(ctx context.Context, states ...ads.State) ([]ads.Ad, error)
	Ad(ctx context.Context, id int32) (ads.Ad, error)
	Invites(ctx context.Context) ([]store.Invite, error)
	SaveInvite(ctx context.Context, i store.Invite) error
	BotNum(ctx context.Context, bot string) (int32, error)
	InviteNames(ctx context.Context, since time.Time) ([]string, error)
	SetJoins(ctx context.Context, name, day string, joined, left int) error
	AdJoinTotals(ctx context.Context) (map[int32]int, error)
	EndIfJoinsReached(ctx context.Context, id int32) (bool, error)
	EndIfViewsReached(ctx context.Context, id int32) (bool, error)
	EndExpired(ctx context.Context, nowMs int64) ([]int32, error)
	OwnerIDs(ctx context.Context) ([]int64, error)
}

// Peers is what is asked of the ممبرها; *members.Members implements it.
type Peers interface {
	Cover(ctx context.Context, chat int64) (string, bool)
	Invite(ctx context.Context, addr string, chat int64, name string) (string, error)
	Stats(ctx context.Context, names []string, fromDay string) ([]linkv1.StatRow, error)
}

// Notifier tells a person something in private.
type Notifier interface {
	Notify(ctx context.Context, userID int64, text string)
}

// Service is the attribution work of one instance.
type Service struct {
	st    Store
	peers Peers
	fleet *fleet.Fleet
	tell  Notifier
	now   func() time.Time
	log   *slog.Logger
	// On reports whether a feature is switched on; nil: every one is.
	On func(ctx context.Context, key string) bool
}

func (s *Service) on(ctx context.Context, keys ...string) bool {
	for _, k := range keys {
		if s.On != nil && !s.On(ctx, k) {
			return false
		}
	}
	return true
}

// New builds the service.
func New(st Store, peers Peers, f *fleet.Fleet, tell Notifier, now func() time.Time, log *slog.Logger) *Service {
	return &Service{st: st, peers: peers, fleet: f, tell: tell, now: now, log: log}
}

// EnsureInvites makes the missing named links: one per (running ad with a
// channel, bot the ad reaches) whose channel a ممبر covers. A channel nobody
// covers keeps the plain link. It returns how many it made.
func (s *Service) EnsureInvites(ctx context.Context) (int, error) {
	running, err := s.st.Ads(ctx, ads.Active)
	if err != nil {
		return 0, fmt.Errorf("attribution: reading ads: %w", err)
	}
	have, err := s.st.Invites(ctx)
	if err != nil {
		return 0, fmt.Errorf("attribution: reading invites: %w", err)
	}
	consumers, err := s.fleet.Consumers(ctx)
	if err != nil {
		return 0, err
	}
	done := map[ads.InviteKey]bool{}
	for _, i := range have {
		done[ads.InviteKey{Ad: i.Ad, Bot: i.Bot}] = true
	}
	made := 0
	for _, a := range running {
		if a.ChatID >= 0 {
			continue
		}
		for _, bot := range ads.Resolve(a.Target, consumers) {
			if made >= maxInvitesPerPass || ctx.Err() != nil {
				return made, ctx.Err()
			}
			if done[ads.InviteKey{Ad: a.ID, Bot: bot}] {
				continue
			}
			ok, err := s.invite(ctx, a, bot)
			if err != nil {
				s.log.Warn("making an invite link", "ad", a.ID, "err", err)
				break // the ممبر of this channel is in trouble: next ad
			}
			if ok {
				made++
			}
		}
	}
	return made, nil
}

// invite makes and stores one link; false (and no error) when no ممبر covers
// the channel.
func (s *Service) invite(ctx context.Context, a ads.Ad, bot string) (bool, error) {
	addr, ok := s.peers.Cover(ctx, a.ChatID)
	if !ok {
		return false, nil
	}
	num, err := s.st.BotNum(ctx, bot)
	if err != nil {
		return false, err
	}
	name := ads.InviteName(a.ID, num)
	url, err := s.peers.Invite(ctx, addr, a.ChatID, name)
	if err != nil {
		return false, err
	}
	return true, s.st.SaveInvite(ctx, store.Invite{Ad: a.ID, Bot: bot, Name: name, URL: url})
}

// EndExpired ends the ads whose end date has passed.
func (s *Service) EndExpired(ctx context.Context) error {
	_, err := s.st.EndExpired(ctx, s.now().UnixMilli())
	return err
}

// PollStats asks the ممبر for the joins of every live link, stores them and
// ends the ads that reached their cap, telling the owners once.
func (s *Service) PollStats(ctx context.Context) error {
	now := s.now()
	names, err := s.st.InviteNames(ctx, now.AddDate(0, 0, -statsLookback))
	if err != nil || len(names) == 0 {
		return err
	}
	rows, askErr := s.peers.Stats(ctx, names, now.UTC().AddDate(0, 0, -statsLookback).Format("2006-01-02"))
	adOf, err := s.adsByName(ctx)
	if err != nil {
		return err
	}
	touched := map[int32]bool{}
	for _, r := range rows {
		if err := s.st.SetJoins(ctx, r.Name, r.Day, r.Joined, r.Left); err != nil {
			return err
		}
		touched[adOf[r.Name]] = true
	}
	for id := range touched {
		if err := s.stopIfReached(ctx, id); err != nil {
			return err
		}
	}
	return askErr
}

func (s *Service) adsByName(ctx context.Context) (map[string]int32, error) {
	list, err := s.st.Invites(ctx)
	if err != nil {
		return nil, err
	}
	m := make(map[string]int32, len(list))
	for _, i := range list {
		m[i.Name] = i.Ad
	}
	return m, nil
}

// stopIfReached ends the ad if its cap is reached and, for the one caller
// that really ended it, tells the owners.
func (s *Service) stopIfReached(ctx context.Context, id int32) error {
	if !s.on(ctx, texts.FeatureLimits) {
		return nil
	}
	ended, err := s.st.EndIfJoinsReached(ctx, id)
	if err != nil || !ended {
		return err
	}
	a, err := s.st.Ad(ctx, id)
	if err != nil {
		return err
	}
	totals, err := s.st.AdJoinTotals(ctx)
	if err != nil {
		return err
	}
	owners, err := s.st.OwnerIDs(ctx)
	if err != nil {
		return err
	}
	for _, o := range owners {
		s.tell.Notify(ctx, o, botcopy.EndedByJoins(a.Title, totals[id]))
	}
	return nil
}

// Run does the background work until ctx ends: every minute it ends expired
// ads and makes missing links, every five it counts joins; a message on wake
// (an ad was just saved) makes the next round happen now.
func (s *Service) Run(ctx context.Context, wake <-chan struct{}) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for round := 0; ; round++ {
		s.round(ctx, round%5 == 0)
		select {
		case <-ctx.Done():
			return
		case <-wake:
		case <-t.C:
		}
	}
}

func (s *Service) round(ctx context.Context, stats bool) {
	if err := s.EndExpired(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("ending expired ads", "err", err)
	}
	if err := s.endByViews(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("ending ads by viewers", "err", err)
	}
	// Ending an ad on its date goes on whatever is switched off; asking the
	// ممبر stops with join buttons, counting or connections.
	if !s.on(ctx, texts.FeatureConnected, texts.FeatureJoinCounting) {
		return
	}
	if _, err := s.EnsureInvites(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("making invite links", "err", err)
	}
	if !stats {
		return
	}
	if err := s.PollStats(ctx); err != nil && ctx.Err() == nil {
		s.log.Warn("counting joins", "err", err)
	}
}
