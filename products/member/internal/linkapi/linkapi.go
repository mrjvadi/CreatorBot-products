// Package linkapi is what the member bot answers to the customer's other bots
// over the link bus (platform-contracts/link/v1): member.check and
// member.channels. The bus, the pairing keys and the signatures belong to
// kit/link; what is decided here is only the answer.
package linkapi

import (
	"context"
	"errors"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/member/internal/check"
	"github.com/mrjvadi/products/member/internal/invite"
	"github.com/mrjvadi/products/member/internal/settings"
)

// Answerer is what the handlers ask; *check.Service implements it.
type Answerer interface {
	Check(ctx context.Context, caller string, chatID, userID int64) (linkv1.CheckResult, error)
	Channels(ctx context.Context) (linkv1.ChannelsResult, error)
}

// Inviter is what member.invite and member.stats ask; *invite.Service
// implements it.
type Inviter interface {
	Link(ctx context.Context, chatID int64, name string) (string, error)
	Stats(ctx context.Context, names []string, fromDay string) ([]invite.Row, error)
}

// Registrar is where handlers are registered; *link.Server implements it.
type Registrar interface {
	Handle(op string, h link.Handler)
}

// Switches is the owner's feature switches; *features.Service implements it.
type Switches interface {
	On(ctx context.Context, key string) bool
}

// Register adds the ops of v1 that a ممبر answers. An op whose feature is off
// answers «feature_off»: the caller then cannot tell, and never takes it for a
// membership. member.invite is checked by the Inviter, which still hands out
// the links it already made.
func Register(r Registrar, a Answerer, inv Inviter, sw Switches) {
	r.Handle(linkv1.OpMemberCheck, gated(sw, settings.FeatureAnswerChecks, checkHandler(a)))
	r.Handle(linkv1.OpMemberChannels, gated(sw, settings.FeatureAnswerChecks, channelsHandler(a)))
	r.Handle(linkv1.OpMemberInvite, gated(sw, settings.FeatureBot, inviteHandler(inv)))
	r.Handle(linkv1.OpMemberStats, gated(sw, settings.FeaturePeerStats, statsHandler(inv)))
}

func gated(sw Switches, feature string, next link.Handler) link.Handler {
	return func(ctx context.Context, peer link.Pair, body []byte) (any, error) {
		if !sw.On(ctx, feature) {
			return nil, link.Errorf("feature_off", "switched off by the owner")
		}
		return next(ctx, peer, body)
	}
}

func checkHandler(a Answerer) link.Handler {
	return func(ctx context.Context, peer link.Pair, body []byte) (any, error) {
		var b linkv1.CheckBody
		if err := linkv1.DecodeBody(body, &b); err != nil {
			return nil, link.Errorf("bad_request", "member.check body: %v", err)
		}
		if err := b.Validate(); err != nil {
			return nil, link.Errorf("bad_request", "member.check body: %v", err)
		}
		res, err := a.Check(ctx, peer.Address, b.ChatID, b.UserID)
		if errors.Is(err, check.ErrLimited) {
			return nil, link.Errorf("rate_limited", "peer %s asks too fast", peer.Address)
		}
		if err != nil {
			return nil, err
		}
		// A client trusts Pass; an answer that contradicts itself is a bug here,
		// and must never be sent.
		if err := res.Validate(); err != nil {
			return nil, err
		}
		return res, nil
	}
}

func channelsHandler(a Answerer) link.Handler {
	return func(ctx context.Context, _ link.Pair, _ []byte) (any, error) {
		return a.Channels(ctx)
	}
}
