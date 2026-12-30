package web

import (
	"net/http"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// featureRoutes: the switch routes are kit/features', on a mux of their own.
func (h *Handler) featureRoutes(m router) {
	sw, err := switches.New(h.Store, h.Log)
	if err != nil {
		panic(err) // the catalogue is fixed and tested
	}
	sub := http.NewServeMux()
	features.Routes(sub, features.HTTP{
		Service: sw,
		Words:   h.Lang.Bundle,
		Allow:   func(r *http.Request) bool { return adminOf(r).Can(admin.Settings) },
		Audit: func(r *http.Request, key, value string) {
			h.audit(r, "feature.set", key, map[string]any{"value": value})
		},
	})
	m.Handle("GET /api/features", sub)
	m.Handle("PUT /api/features/{key}", sub)
}
