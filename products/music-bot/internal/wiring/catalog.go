package wiring

import "github.com/mrjvadi/products/music-bot/internal/domain"

// SeedCatalog returns sample plan seeds; prices need owner confirmation
// and the central archive needs a licensed source before sale.
type CatalogItem struct {
	Plan           domain.Plan
	NeedsRealPrice bool
	Sellable       bool
}

func SeedCatalog() []CatalogItem {
	return []CatalogItem{
		{Plan: domain.PlanFree, NeedsRealPrice: true, Sellable: false},
		{Plan: domain.PlanPro, NeedsRealPrice: true, Sellable: false},
		{Plan: domain.PlanBusiness, NeedsRealPrice: true, Sellable: false},
	}
}
