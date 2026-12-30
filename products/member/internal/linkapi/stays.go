package linkapi

import (
	"context"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/member/internal/settings"
)

// productPromo is the only kind of bot that reads stays.
const productPromo = "promo"

// Stays is who came in through a bot's links; *stays.Stays implements it.
type Stays interface {
	Claim(ctx context.Context, peer string, chatID int64, name string) error
	Feed(ctx context.Context, peer string, after int64) (memberlink.StaysResult, error)
}

// RegisterStays adds member.stays and records whose each link of member.invite
// is. Register comes first: this takes member.invite over.
func RegisterStays(r Registrar, inv Inviter, st Stays, sw Switches) {
	r.Handle(linkv1.OpMemberInvite, gated(sw, settings.FeatureBot, claiming(inviteHandler(inv), st)))
	r.Handle(memberlink.OpStays, gated(sw, settings.FeatureLinkPeople, staysHandler(st)))
}

func claiming(next link.Handler, st Stays) link.Handler {
	return func(ctx context.Context, peer link.Pair, body []byte) (any, error) {
		res, err := next(ctx, peer, body)
		if err != nil || peer.Product != productPromo {
			return res, err
		}
		var b linkv1.InviteBody
		if err := linkv1.DecodeBody(body, &b); err != nil {
			return nil, err
		}
		return res, st.Claim(ctx, peer.Address, b.ChatID, b.Name)
	}
}

func staysHandler(st Stays) link.Handler {
	return func(ctx context.Context, peer link.Pair, body []byte) (any, error) {
		var b memberlink.StaysBody
		if err := linkv1.DecodeBody(body, &b); err != nil || b.After < 0 {
			return nil, link.Errorf("bad_request", "member.stays body")
		}
		if peer.Product != productPromo {
			return nil, link.Errorf("forbidden", "only a promo bot reads stays")
		}
		return st.Feed(ctx, peer.Address, b.After)
	}
}
