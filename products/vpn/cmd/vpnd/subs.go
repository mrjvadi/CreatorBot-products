package main

import (
	"time"

	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// newKeeper keeps the accounts of services with a sub, and composes their lists
// for links.
func newKeeper(p *run.Process, st *store.Store, links *delivery.Resolver) (*legs.Keeper, error) {
	k, err := legs.New(legs.Options{Store: st, Open: connector(st), Lines: links.Configs, Now: time.Now, Log: p.Log})
	if err != nil {
		return nil, err
	}
	links.Subs = k
	return k, nil
}
