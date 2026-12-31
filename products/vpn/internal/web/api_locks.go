package web

import (
	"context"
	"github.com/mrjvadi/products/kit/plantype"
	"net/http"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// ForceJoin is what the forced-join page needs; nil leaves the routes off.
type ForceJoin struct {
	Repo  forcejoin.Repo
	API   forcejoin.API
	BotID int64
}

// lockRoutes: the routes are kit/forcejoin's, on a mux of their own. They need
// the settings permission, like the switch that turns the lock on.
func (h *Handler) lockRoutes(m router) {
	cfg := h.ForceJoin
	if cfg == nil {
		return
	}
	sw, err := switches.New(h.Store, h.Log)
	if err != nil {
		panic(err) // the catalogue is fixed and tested
	}
	allow := func(r *http.Request) bool { return adminOf(r).Can(admin.Settings) }
	sub := http.NewServeMux()
	forcejoin.Routes(sub, forcejoin.HTTP{
		Service: forcejoin.Service{PlanProvider: plantype.Shared().Plan, Repo: cfg.Repo, LinkName: "vpn",
			Verifier: forcejoin.Verifier{API: cfg.API, BotID: cfg.BotID}},
		Allow: allow, Read: allow,
		Off: func(ctx context.Context) bool { return !sw.On(ctx, switches.ForceJoin) },
	})
	for _, p := range []string{"GET /api/locks", "POST /api/locks", "PATCH /api/locks/{id}", "DELETE /api/locks/{id}", "POST /api/locks/{id}/check"} {
		m.Handle(p, sub)
	}
}
