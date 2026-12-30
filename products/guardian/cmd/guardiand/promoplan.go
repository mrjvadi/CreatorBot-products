package main

import (
	"context"

	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/run"
)

// promoWiring is how the guardian uses the owner's paired promo bots. Without
// a bus (bus nil) nothing can be pulled and there are no ads: Ads is nil, Links
// is the plain pairing store, Sightings is nil and Run does nothing.
type promoWiring struct {
	Ads       promoplan.Source
	Sightings bot.Sighter
	Links     link.Store
	Run       func(ctx context.Context)
}

func wirePromo(p *run.Process, c parts, mb *memberlink.Wiring, bus *natsx.Conn, on, sightings func(context.Context) bool) promoWiring {
	if bus == nil {
		return promoWiring{Links: mb.Links, Run: func(context.Context) {}}
	}
	pp := promoplan.New(promoplan.Config{On: on, Pairs: mb.Links, Plans: promoplan.NewPGStore(c.st.Pool()), Log: p.Log,
		Caller: link.NewClient(bus.Raw(), mb.Self, mb.Links, p.Log)})
	seen := promoplan.NewReporter(pp, sightings)
	both := func(ctx context.Context) {
		done := make(chan struct{})
		go func() { defer close(done); seen.Run(ctx) }()
		pp.Run(ctx)
		<-done
	}
	return promoWiring{Ads: pp, Sightings: seen, Links: pp.Watch(mb.Links), Run: both}
}
