package main

import (
	"context"
	"slices"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"

	"github.com/mrjvadi/memberbot/internal/pool"
	"github.com/mrjvadi/memberbot/internal/poster"
	"github.com/mrjvadi/memberbot/internal/store"
)

// The operator's side of the poster role (SPEC-POSTER.md).

// loadRoles reads the roles the operator set, before any bot starts.
func (m *manager) loadRoles(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	roles, err := m.db.Roles(ctx)
	if err != nil {
		return err
	}
	for id, role := range roles {
		m.r.setRole(id, role)
	}
	return nil
}

// View is the pool's view, saying whether it can be changed.
func (m *manager) View(ctx context.Context, req memberv1.PoolRequest) (memberv1.PoolReply, error) {
	reply, err := m.r.pool.View(req)
	reply.Manageable = m.manageable()
	if err != nil || m.db == nil {
		return reply, err
	}
	if reply.PosterOn, err = m.db.PosterOn(ctx); err != nil {
		return reply, err
	}
	var posters []*memberv1.PoolBot
	for i := range reply.Bots {
		if slices.Contains(reply.Bots[i].Roles, memberv1.RolePoster) {
			posters = append(posters, &reply.Bots[i])
		}
	}
	if len(posters) > 0 {
		m.posterFacts(ctx, posters)
	}
	return reply, nil
}

// Roles sets what one bot is for.
func (m *manager) Roles(ctx context.Context, req memberv1.PoolRolesRequest) (memberv1.PoolActionReply, error) {
	var none memberv1.PoolActionReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	b := m.find(req.BotID)
	if b == nil {
		return none, errNoBot
	}
	demand, err := m.db.DemandSince(ctx, time.Now().Add(-demandWindow), demandRows)
	if err != nil {
		return none, err
	}
	chats := make([]int64, 0, len(demand))
	seen := map[int64]bool{}
	for _, d := range demand {
		if !seen[d.Chat] {
			seen[d.Chat] = true
			chats = append(chats, d.Chat)
		}
	}
	role := store.Role{Member: req.Member, Poster: req.Poster}
	if err := m.db.SetRole(ctx, req.Actor, req.BotID, role, b.Username()); err != nil {
		return none, err
	}
	m.r.setRole(req.BotID, role)
	m.r.pool.SetRoles(ctx, b, role.Member, role.Poster, chats)
	return memberv1.PoolActionReply{Bot: m.row(ctx, b)}, nil
}

// Probe checks again what a poster bot may send.
func (m *manager) Probe(ctx context.Context, req memberv1.PoolBotRequest) (memberv1.PoolProbeReply, error) {
	var none memberv1.PoolProbeReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	b := m.find(req.BotID)
	if b == nil {
		return none, errNoBot
	}
	client, _ := m.r.entry(b)
	if m.poster == nil || client == nil || !b.Poster() || !b.Healthy() {
		return none, errorsv1.New(errorsv1.CodeFailedPrecondition, "that bot cannot be probed: it is not a healthy poster bot here")
	}
	if err := m.db.Audit(ctx, req.Actor, store.ActionProbe, b.ID(), b.Username()); err != nil {
		return none, err
	}
	groups, channels := m.poster.Probe(ctx, poster.Bot{ID: b.ID(), Username: b.Username(), TG: client}, req.Actor)
	return memberv1.PoolProbeReply{Bot: m.row(ctx, b), GroupsReason: groups, ChannelReason: channels}, nil
}

// PosterSwitch turns posting through helpers on or off for the platform.
func (m *manager) PosterSwitch(ctx context.Context, req memberv1.PoolPosterRequest) (memberv1.PoolPosterReply, error) {
	var none memberv1.PoolPosterReply
	if err := req.Validate(); err != nil {
		return none, invalid(err)
	}
	if err := m.ready(); err != nil {
		return none, err
	}
	if err := m.db.SetPosterOn(ctx, req.Actor, req.On, time.Now()); err != nil {
		return none, err
	}
	return memberv1.PoolPosterReply{On: req.On}, nil
}

// row is one bot as the panel sees it, with what is known of it as a poster.
func (m *manager) row(ctx context.Context, b *pool.Bot) memberv1.PoolBot {
	row := m.r.pool.Row(b)
	if m.db != nil && b.Poster() {
		m.posterFacts(ctx, []*memberv1.PoolBot{&row})
	}
	return row
}

// posterFacts fills load and capability. What cannot be read stays unknown.
func (m *manager) posterFacts(ctx context.Context, rows []*memberv1.PoolBot) {
	caps, err := m.db.Caps(ctx)
	if err != nil {
		m.log.Warn("reading capabilities", "err", err)
	}
	posts, err := m.db.PostsSince(ctx, time.Now().Add(-time.Hour))
	if err != nil {
		m.log.Warn("reading loads", "err", err)
	}
	for _, row := range rows {
		chats, err := m.db.BotChats(ctx, row.ID)
		if err != nil {
			m.log.Warn("reading chats", "err", err)
		}
		row.PostsPerHour, row.PosterChats = posts[row.ID], len(chats)
		c := caps[row.ID]
		var last time.Time
		value := func(scope string) string {
			v, ok := c[scope]
			if !ok {
				return string(posterv1.Unknown)
			}
			if v.At.After(last) {
				last = v.At
			}
			return v.Value
		}
		row.Groups, row.Channels = value("groups"), value("channels")
		row.GroupsIcon, row.ChannelsIcon = value("groups_icon"), value("channels_icon")
		if !last.IsZero() {
			row.Probed = &last
		}
	}
}
