package delivery

import (
	"context"

	"github.com/mrjvadi/products/vpn/internal/linkaddr"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// Subs composes the lines of a service that has a sub (package legs).
type Subs interface {
	SubLines(ctx context.Context, v store.Service, rules func(store.Panel) linkaddr.Rules) ([]string, bool)
}

// SubFeed is the list of a service with a sub, the same for the page, the
// feed and the bot's own message; false when the usual rule applies.
func (r *Resolver) SubFeed(ctx context.Context, v store.Service) ([]string, bool) {
	if r.Subs == nil {
		return nil, false
	}
	return r.Subs.SubLines(ctx, v, r.Rules)
}
