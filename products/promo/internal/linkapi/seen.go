package linkapi

import (
	"context"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// seenWindow is how old a sighting may be; a bot queues them for a little while
// only. Older or future times are read as now.
const seenWindow = 48 * time.Hour

// Sightings records who was shown an ad's button; *reports.Reports implements
// it.
type Sightings interface {
	// Sighted notes that bot reports sightings, and records items.
	Sighted(ctx context.Context, bot string, items []promoplan.Seen) error
}

// RegisterSeen adds promo.seen. A bot can only report buttons of ads aimed at
// it; anything else in a batch is left out.
func RegisterSeen(r Registrar, src Source, rec Sightings, sw Switches, now func() time.Time) {
	r.Handle(promoplan.OpSeen, seenHandler(src, rec, sw, now))
}

func seenHandler(src Source, rec Sightings, sw Switches, now func() time.Time) link.Handler {
	return func(ctx context.Context, peer link.Pair, body []byte) (any, error) {
		var req promoplan.SeenBody
		if err := linkv1.DecodeBody(body, &req); err != nil || req.Validate() != nil {
			return nil, link.Errorf("bad_request", "promo.seen body")
		}
		if peer.Role != link.Provider {
			return nil, link.Errorf("not_a_bot", "peer %s is not a bot served by this one", peer.Address)
		}
		if !sw.On(ctx, texts.FeatureConnected) || !sw.On(ctx, texts.FeatureAdPeople) {
			return nil, link.Errorf("feature_off", "sightings are not recorded")
		}
		items, err := aimedAt(ctx, src, peer.Address, req.Items, now())
		if err != nil {
			return nil, err
		}
		return nil, rec.Sighted(ctx, peer.Address, items)
	}
}

// aimedAt keeps the items whose ad is shown by the bot at address.
func aimedAt(ctx context.Context, src Source, address string, items []promoplan.Seen, now time.Time) ([]promoplan.Seen, error) {
	if len(items) == 0 {
		return nil, nil
	}
	list, err := src.Ads(ctx, ads.Active, ads.Paused, ads.Ended)
	if err != nil {
		return nil, err
	}
	tags, err := src.BotTags(ctx)
	if err != nil {
		return nil, err
	}
	consumer := ads.Consumer{Address: address, Tags: tags[address]}
	mine := make(map[int64]bool, len(list))
	for _, a := range list {
		mine[int64(a.ID)] = a.Target.Reaches(consumer)
	}
	var out []promoplan.Seen
	for _, x := range items {
		if !mine[x.Button] {
			continue
		}
		if at := time.UnixMilli(x.At); at.After(now) || now.Sub(at) > seenWindow {
			x.At = now.UnixMilli()
		}
		out = append(out, x)
	}
	return out, nil
}
