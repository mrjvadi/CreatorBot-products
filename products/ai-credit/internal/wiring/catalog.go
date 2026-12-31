package wiring

// CatalogItem is a seed catalog entry. Sample prices are explicitly
// not sellable until the owner sets a real price from real provider
// cost; no fake provider/price is presented as real.
type CatalogItem struct {
	ID             string
	TitleFA        string
	TitleEN        string
	Plan           string
	NeedsRealPrice bool
	Sellable       bool
}

// SeedCatalog returns plan/tier seeds for local wiring (fa/en,
// English digits). All items need real pricing before sale.
func SeedCatalog() []CatalogItem {
	return []CatalogItem{
		{ID: "ai-free", TitleFA: "پلن رایگان", TitleEN: "Free plan", Plan: "free", NeedsRealPrice: true, Sellable: false},
		{ID: "ai-single", TitleFA: "اشتراک تکی 1 ماهه", TitleEN: "Single subscription 1 month", Plan: "single", NeedsRealPrice: true, Sellable: false},
		{ID: "ai-bulk", TitleFA: "اشتراک عمده 1 ماهه", TitleEN: "Bulk subscription 1 month", Plan: "bulk", NeedsRealPrice: true, Sellable: false},
	}
}
