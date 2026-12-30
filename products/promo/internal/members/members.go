// Package members is how the promo bot talks to the customer's paired ممبر
// bots: the channels they administer (for the picker and to know which
// channel is covered), the named invite links, and the join counters.
// Everything goes over kit/link; a ممبر that cannot be asked is skipped, never
// fatal, because attribution is statistics and must not block the ads.
package members

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/membership"
)

// Caller asks a paired bot; *link.Client implements it.
type Caller interface {
	Call(ctx context.Context, peerAddress, op string, req, resp any) error
}

// Pairs lists the pairings; link.Store implements it.
type Pairs interface {
	List(ctx context.Context) ([]link.Pair, error)
}

// Listing is what the channel picker shows.
type Listing = memberlink.Listing

// Members is the set of paired ممبر bots, read from the pairings on every use
// so one added or removed in the panel counts at once.
type Members struct {
	call  Caller
	pairs Pairs
	now   func() time.Time
	log   *slog.Logger

	// On reports whether connections are switched on; nil: always. While off
	// no ممبر is asked.
	On func(ctx context.Context) bool

	mu    sync.Mutex
	peers map[string]*membership.MemberPeer
}

// New builds Members. call may be nil when there is no bus: nothing can then
// be asked and every answer says so.
func New(call Caller, pairs Pairs, now func() time.Time, log *slog.Logger) *Members {
	return &Members{call: call, pairs: pairs, now: now, log: log, peers: map[string]*membership.MemberPeer{}}
}

// Enabled reports whether a bus is there.
func (m *Members) Enabled() bool { return m.call != nil }

type member struct {
	pair link.Pair
	peer *membership.MemberPeer
}

// connected is the ممبر pairings that are connected, with their peers.
func (m *Members) connected(ctx context.Context) ([]member, error) {
	if !m.Enabled() || m.On != nil && !m.On(ctx) {
		return nil, nil
	}
	ps, err := m.pairs.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("members: reading the pairings: %w", err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []member
	for _, p := range ps {
		if p.Product != memberlink.ProductMember || p.Role != link.Consumer || p.ConnectedAt == nil {
			continue
		}
		peer, ok := m.peers[p.Address]
		if !ok {
			peer = membership.NewMemberPeer(m.call, p.Address, nil, m.now, m.log)
			m.peers[p.Address] = peer
		}
		out = append(out, member{p, peer})
	}
	return out, nil
}

// Channels lists what the paired ممبرها administer, fetched now. A ممبر that
// cannot be asked is named in Unreachable and the rest still show.
func (m *Members) Channels(ctx context.Context) (Listing, error) {
	out := Listing{Enabled: m.Enabled(), Channels: []memberlink.Channel{}, Unreachable: []string{}}
	ms, err := m.connected(ctx)
	if err != nil {
		return out, err
	}
	for _, x := range ms {
		if err := x.peer.Refresh(ctx); err != nil {
			out.Unreachable = append(out.Unreachable, x.pair.Username)
			continue
		}
		chs, err := x.peer.Channels(ctx)
		if err != nil {
			out.Unreachable = append(out.Unreachable, x.pair.Username)
			continue
		}
		for _, c := range chs {
			out.Channels = append(out.Channels, memberlink.Channel{Channel: c, Member: x.pair.Username})
		}
	}
	return out, nil
}

// Cover is the address of a ممبر that administers chat and is healthy there;
// ok is false when none does (B4: then the plain link is used).
func (m *Members) Cover(ctx context.Context, chat int64) (string, bool) {
	ms, err := m.connected(ctx)
	if err != nil {
		m.log.Warn("members: finding a cover", "err", err)
		return "", false
	}
	for _, x := range ms {
		chs, err := x.peer.Channels(ctx)
		if err != nil {
			continue
		}
		if slices.ContainsFunc(chs, func(c linkv1.Channel) bool { return c.ChatID == chat && c.OK }) {
			return x.pair.Address, true
		}
	}
	return "", false
}

// Invite asks the ممبر at addr for the named link of chat. The ممبر answers
// the same link for the same name, so asking again is harmless.
func (m *Members) Invite(ctx context.Context, addr string, chat int64, name string) (string, error) {
	body := linkv1.InviteBody{ChatID: chat, Name: name}
	if err := body.Validate(); err != nil {
		return "", err
	}
	if !m.Enabled() {
		return "", errors.New("members: there is no bus")
	}
	var out linkv1.InviteResult
	if err := m.call.Call(ctx, addr, linkv1.OpMemberInvite, body, &out); err != nil {
		return "", fmt.Errorf("members: member.invite: %w", err)
	}
	if err := out.Validate(); err != nil {
		return "", fmt.Errorf("members: member.invite answer: %w", err)
	}
	return out.URL, nil
}

// Stats asks every paired ممبر about names since fromDay (YYYY-MM-DD) and
// merges the rows. It returns what it got together with an error naming the
// ممبرها that did not answer; the rows are still good to use.
func (m *Members) Stats(ctx context.Context, names []string, fromDay string) ([]linkv1.StatRow, error) {
	ms, err := m.connected(ctx)
	if err != nil || len(names) == 0 {
		return nil, err
	}
	var rows []linkv1.StatRow
	var failed []error
	for _, x := range ms {
		for chunk := range slices.Chunk(names, linkv1.MaxStatNames) {
			var out linkv1.StatsResult
			err := m.call.Call(ctx, x.pair.Address, linkv1.OpMemberStats, linkv1.StatsBody{Names: chunk, FromDay: fromDay}, &out)
			if err == nil {
				err = out.Validate()
			}
			if err != nil {
				failed = append(failed, fmt.Errorf("member.stats from %s: %w", x.pair.Username, err))
				break
			}
			rows = append(rows, out.Rows...)
		}
	}
	return rows, errors.Join(failed...)
}
