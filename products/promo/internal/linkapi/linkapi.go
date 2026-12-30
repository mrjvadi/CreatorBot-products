// Package linkapi is what the promo bot answers to the customer's other bots
// over the link bus (platform-contracts/link/v1): promo.plan. The bus, the
// pairing keys and the signatures belong to kit/link; what is decided here is
// only the plan a bot gets.
package linkapi

import (
	"context"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/settings"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// PlanValidity is how long a bot may keep showing a plan without pulling a
// fresh one; promo being down changes nothing for that long (B2).
const PlanValidity = 7 * 24 * time.Hour

// Source is what the plan is built from; *store.Store implements it.
type Source interface {
	Ads(ctx context.Context, states ...ads.State) ([]ads.Ad, error)
	InviteMap(ctx context.Context) (ads.Invites, error)
	BotTags(ctx context.Context) (map[string][]int32, error)
	Settings(ctx context.Context) (map[string]string, error)
}

// Switches is the owner's feature switches; *features.Service implements it.
type Switches interface {
	On(ctx context.Context, key string) bool
}

// Registrar is where handlers are registered; *link.Server implements it.
type Registrar interface {
	Handle(op string, h link.Handler)
}

// Register adds promo.plan.
func Register(r Registrar, src Source, sw Switches, now func() time.Time) {
	r.Handle(linkv1.OpPromoPlan, planHandler(src, sw, now))
}

func planHandler(src Source, sw Switches, now func() time.Time) link.Handler {
	return func(ctx context.Context, peer link.Pair, body []byte) (any, error) {
		var req linkv1.PlanRequest
		if err := linkv1.DecodeBody(body, &req); err != nil {
			return nil, link.Errorf("bad_request", "promo.plan body: %v", err)
		}
		if err := req.Validate(); err != nil {
			return nil, link.Errorf("bad_request", "promo.plan body: %v", err)
		}
		if peer.Role != link.Provider {
			return nil, link.Errorf("not_a_bot", "peer %s is not a bot served by this one", peer.Address)
		}
		plan, err := PlanFor(ctx, src, sw, peer.Address, now())
		if err != nil {
			return nil, err
		}
		out := linkv1.Plan{Rev: plan.Rev, ValidUntil: now().Add(PlanValidity).UnixMilli(), Buttons: []linkv1.PlanButton{}, MaxButtons: plan.MaxButtons}
		if req.Rev == plan.Rev {
			out.Unchanged = true
			return out, nil
		}
		out.Buttons = plan.Buttons
		return out, nil
	}
}

// PlanFor builds the plan of the bot at address. With join buttons switched
// off it is the empty plan, so the bots take the buttons down at their next
// pull; with counting off the buttons carry their plain links.
func PlanFor(ctx context.Context, src Source, sw Switches, address string, now time.Time) (ads.Plan, error) {
	list, err := src.Ads(ctx, ads.Active)
	if err != nil {
		return ads.Plan{}, err
	}
	inv, err := src.InviteMap(ctx)
	if err != nil {
		return ads.Plan{}, err
	}
	if !sw.On(ctx, texts.FeatureJoinButtons) || !sw.On(ctx, texts.FeatureConnected) {
		list = nil
	}
	if !sw.On(ctx, texts.FeatureJoinCounting) {
		inv = nil
	}
	tags, err := src.BotTags(ctx)
	if err != nil {
		return ads.Plan{}, err
	}
	set, err := src.Settings(ctx)
	if err != nil {
		return ads.Plan{}, err
	}
	consumer := ads.Consumer{Address: address, Tags: tags[address]}
	return ads.BuildPlan(list, consumer, inv, now.UnixMilli(), settings.Set(set).MaxButtons()), nil
}
