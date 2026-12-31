package wiring

import "github.com/mrjvadi/products/downloader/internal/domain"

// SeedCatalog returns sample plan prices. NeedsRealPrice: owner sets
// real prices; seed alone is not a sellable price list.
type CatalogItem struct {
	Tier           domain.Tier
	MonthlyMilli   int64
	NeedsRealPrice bool
	Sellable       bool
}

func SeedCatalog() []CatalogItem {
	var out []CatalogItem
	for _, p := range domain.DefaultPrices() {
		out = append(out, CatalogItem{Tier: p.Tier, MonthlyMilli: p.MonthlyMilli, NeedsRealPrice: true, Sellable: false})
	}
	return out
}
