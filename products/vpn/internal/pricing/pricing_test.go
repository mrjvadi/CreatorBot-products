package pricing_test

import (
	"testing"

	"github.com/mrjvadi/products/vpn/internal/pricing"
)

func TestACustomPlanCostsItsVolumePlusItsTime(t *testing.T) {
	if got := pricing.Custom(20, 45, 100, 10); got != 2450 {
		t.Fatal(got)
	}
	if got := pricing.Custom(-1, -1, 100, 10); got != 0 {
		t.Fatal(got)
	}
}
