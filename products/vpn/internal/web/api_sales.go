package web

import (
	"context"

	"github.com/mrjvadi/products/vpn/internal/store"
)

// growthStore is what the sales settings screens need of the store.
type growthStore interface {
	Discounts(ctx context.Context) ([]store.Discount, error)
	SaveDiscount(ctx context.Context, d store.Discount) (store.Discount, error)
	DeleteDiscount(ctx context.Context, id int) error
	ImportProducts(ctx context.Context, in []store.ProductInput) ([]int, []string, error)
	SetSettings(ctx context.Context, values map[string]string) error
	Referrals(ctx context.Context, f store.ReferralFilter) ([]store.Invited, error)
	ReferralTotals(ctx context.Context) (paid, reversed map[string]int64, err error)
}

// growthRoutes: discount codes, plan templates, custom plan, free trial and referral.
func (h *Handler) growthRoutes(m router) {
	h.discountRoutes(m)
	h.referralRoutes(m)
	m.HandleFunc("GET /api/plan-templates", h.listTemplates)
	m.HandleFunc("POST /api/plan-templates/import", h.importTemplates)
	m.HandleFunc("GET /api/sales/custom", h.getCustom)
	m.HandleFunc("PUT /api/sales/custom", h.putCustom)
	m.HandleFunc("GET /api/sales/trial", h.getTrial)
	m.HandleFunc("PUT /api/sales/trial", h.putTrial)
}
