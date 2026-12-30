package web_test

import (
	"testing"

	"github.com/mrjvadi/products/kit/features/featurecover"
	"github.com/mrjvadi/products/uploader/internal/switches"
)

// Every command, button, job and panel route or page belongs to a switch or is
// listed with the reason it has none. A new one in neither fails.
func TestEverySurfaceHasASwitchOrAReason(t *testing.T) {
	m := featurecover.Map{Features: map[string][]string{}, Exempt: map[string][]string{}}
	for key, surfaces := range switches.Surfaces {
		m.Features[key] = switches.List(surfaces)
	}
	for reason, surfaces := range switches.Exempt {
		m.Exempt[reason] = switches.List(surfaces)
	}
	featurecover.Check(t, switches.Catalogue, featurecover.Source{
		Bot: []string{"../bot"}, Code: []string{".", "../../cmd/uploaderd"}, Web: "../../web/src", Kit: "../../../kit",
		Goroutines: true,
	}, m)
}
