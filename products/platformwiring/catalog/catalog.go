// Package catalog is the creator catalog seed contract: one seed per
// product, fa/en, subscription-only pricing placeholder owned by the
// owner (price is never invented by a bot; 0 = owner sets it in console).
package catalog

import (
	"errors"
	"fmt"
	"strings"
)

var ErrInvalidSeed = errors.New("kit/catalog: invalid seed")

type PlanSeed struct {
	Tier       string `json:"tier"`             // free | pro | business
	MonthlyTON int64  `json:"monthly_ton_nano"` // 0 = owner sets price; not a sale price
	AdsOnFree  bool   `json:"ads_on_free_tier"`
}

type Seed struct {
	Slug         string     `json:"slug"`
	Kind         string     `json:"kind"` // bot | module (module = inside a host bot only)
	HostSlugs    []string   `json:"host_slugs,omitempty"`
	NameFA       string     `json:"name_fa"`
	NameEN       string     `json:"name_en"`
	DescFA       string     `json:"desc_fa"`
	DescEN       string     `json:"desc_en"`
	DisclosureFA string     `json:"disclosure_fa,omitempty"` // sale-page limitation, if any
	DisclosureEN string     `json:"disclosure_en,omitempty"`
	Plans        []PlanSeed `json:"plans"`
	// Sellable stays false until the owner sets prices and the bot's
	// P0s close. A module is never sellable standalone.
	Sellable bool `json:"sellable"`
}

func (s Seed) Validate() error {
	if s.Slug == "" || s.NameFA == "" || s.NameEN == "" || s.DescFA == "" || s.DescEN == "" {
		return fmt.Errorf("%w: slug + fa/en name/desc required", ErrInvalidSeed)
	}
	if s.Kind != "bot" && s.Kind != "module" {
		return fmt.Errorf("%w: kind must be bot|module", ErrInvalidSeed)
	}
	if s.Kind == "module" && s.Sellable {
		return fmt.Errorf("%w: module is never sellable standalone", ErrInvalidSeed)
	}
	if s.Sellable {
		for _, p := range s.Plans {
			if p.Tier != "free" && p.MonthlyTON <= 0 {
				return fmt.Errorf("%w: sellable requires owner-set prices", ErrInvalidSeed)
			}
		}
	}
	if s.Kind == "module" && len(s.HostSlugs) == 0 {
		return fmt.Errorf("%w: module seed needs host_slugs (no standalone sale)", ErrInvalidSeed)
	}
	if (s.DisclosureFA == "") != (s.DisclosureEN == "") {
		return fmt.Errorf("%w: disclosure must be fa+en or neither", ErrInvalidSeed)
	}
	seen := map[string]bool{}
	for _, p := range s.Plans {
		if p.Tier == "" || seen[p.Tier] || p.MonthlyTON < 0 {
			return fmt.Errorf("%w: bad/duplicate plan tier", ErrInvalidSeed)
		}
		seen[p.Tier] = true
	}
	if !seen["free"] {
		return fmt.Errorf("%w: free plan required", ErrInvalidSeed)
	}
	// No intermediary model may be advertised in a seed.
	joined := strings.ToLower(s.DescFA + s.DescEN + s.DisclosureFA + s.DisclosureEN)
	for _, banned := range []string{"escrow", "commission on sales", "کارمزد از فروش"} {
		if strings.Contains(joined, banned) {
			return fmt.Errorf("%w: banned money model in seed text: %s", ErrInvalidSeed, banned)
		}
	}
	return nil
}
