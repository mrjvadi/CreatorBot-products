// Package fleet is the customer's connected bots as the promo bot sees them:
// the pairings it made as provider, each with the tags the owner gave it.
package fleet

import (
	"context"
	"fmt"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/promo/internal/ads"
)

// Pairs lists the pairings; link.Store implements it.
type Pairs interface {
	List(ctx context.Context) ([]link.Pair, error)
}

// Tagger reads the tags of every bot; *store.Store implements it.
type Tagger interface {
	BotTags(ctx context.Context) (map[string][]int32, error)
}

// Bot is one connected bot.
type Bot struct {
	Pair link.Pair
	Tags []int32
}

// Consumer is the bot in the form the plan builder reads.
func (b Bot) Consumer() ads.Consumer { return ads.Consumer{Address: b.Pair.Address, Tags: b.Tags} }

// Fleet reads the bots on every call, so a pairing or a tag changed in the
// panel counts at once.
type Fleet struct {
	pairs Pairs
	tags  Tagger
}

// New builds a Fleet.
func New(pairs Pairs, tags Tagger) *Fleet { return &Fleet{pairs: pairs, tags: tags} }

// Bots lists the connected bots that this bot serves: pairings made as
// provider and confirmed, oldest first.
func (f *Fleet) Bots(ctx context.Context) ([]Bot, error) {
	ps, err := f.pairs.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("fleet: reading the pairings: %w", err)
	}
	tags, err := f.tags.BotTags(ctx)
	if err != nil {
		return nil, fmt.Errorf("fleet: reading the tags: %w", err)
	}
	out := []Bot{}
	for _, p := range ps {
		if p.Role == link.Provider && p.ConnectedAt != nil {
			out = append(out, Bot{Pair: p, Tags: tags[p.Address]})
		}
	}
	return out, nil
}

// Consumers is Bots in the plan builder's form.
func (f *Fleet) Consumers(ctx context.Context) ([]ads.Consumer, error) {
	bs, err := f.Bots(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ads.Consumer, len(bs))
	for i, b := range bs {
		out[i] = b.Consumer()
	}
	return out, nil
}

// Find is the connected bot at address.
func (f *Fleet) Find(ctx context.Context, address string) (Bot, bool, error) {
	bs, err := f.Bots(ctx)
	if err != nil {
		return Bot{}, false, err
	}
	for _, b := range bs {
		if b.Pair.Address == address {
			return b, true, nil
		}
	}
	return Bot{}, false, nil
}
