package delivery

import "github.com/mrjvadi/products/vpn/internal/store"

// Extra are the single configs shown beside a panel's subscription link, when
// the panel gave them; other answers already hold everything.
func (r *Resolver) Extra(res Result, p store.Panel, links []string) []string {
	if res.Kind != Subscription {
		return nil
	}
	return r.Rules(p).Links(links)
}
