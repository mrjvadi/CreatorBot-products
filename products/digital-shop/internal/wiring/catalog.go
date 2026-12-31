package wiring

import "github.com/mrjvadi/products/digital-shop/internal/domain"

// SeedCatalog exposes the base catalog seed. Every SKU needs a real
// supplier price; none is sellable from seed alone.
func SeedCatalog() []domain.SKU { return domain.BaseCatalog() }

// Sellable reports the price guard for one listing.
func Sellable(sku domain.SKU, l domain.Listing) bool {
	return l.Enabled && (!sku.NeedsPrice || l.PriceVerified)
}
