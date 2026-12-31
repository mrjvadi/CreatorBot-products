package platformwiring

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Every transferred bot ships a catalog seed with Sellable=false and
// PriceSet=false; the anonymous inbox seed is a module with hosts.
func TestCatalogSeedsNotSellable(t *testing.T) {
	for _, e := range GroupABEntries() {
		raw, err := os.ReadFile(filepath.Join("..", e.Slug, "catalog-seed.json"))
		if err != nil {
			t.Fatalf("%s: %v", e.Slug, err)
		}
		var seed struct {
			Slug      string   `json:"slug"`
			Kind      string   `json:"kind"`
			HostSlugs []string `json:"host_slugs"`
			Sellable  bool     `json:"sellable"`
			PriceSet  bool     `json:"price_set"`
		}
		if err := json.Unmarshal(raw, &seed); err != nil {
			t.Fatalf("%s: %v", e.Slug, err)
		}
		if seed.Slug != e.Slug || seed.Sellable || seed.PriceSet {
			t.Fatalf("%s seed must stay unsellable and unpriced: %+v", e.Slug, seed)
		}
		if e.ModuleOnly && (seed.Kind != "module" || len(seed.HostSlugs) == 0) {
			t.Fatalf("%s seed must be a module with hosts: %+v", e.Slug, seed)
		}
	}
}
