package delivery

import "github.com/mrjvadi/products/vpn/internal/store"

// Extra are the single configs shown beside a link. The panel's own
// subscription link is never given (LAW-BOT-VPN-10), and our page and our
// config list already hold everything, so there is nothing extra.
func (r *Resolver) Extra(res Result, p store.Panel, links []string) []string {
	return nil
}
