package archive

import (
	"testing"

	archivev1 "github.com/mrjvadi/platform-contracts/archive/v1"
)

func TestAVariantIsNamedInTheCodeTitleAndNothingElseChanges(t *testing.T) {
	ep := archivev1.Item{Kind: archivev1.KindSeries, Title: "Originals", Season: 5, Episode: 1}
	cases := []struct {
		name    string
		it      archivev1.Item
		title   string
		folders int
	}{
		{"no variant is as before", ep, "قسمت 1", 3},
		{"dub", withVariant1(ep, archivev1.VariantDub), "قسمت 1 · دوبله", 3},
		{"sub", withVariant1(ep, archivev1.VariantSub), "قسمت 1 · زیرنویس", 3},
		{"variant then quality", func() archivev1.Item { i := withVariant1(ep, archivev1.VariantDub); i.Quality = "1080"; return i }(), "قسمت 1 · دوبله · 1080", 3},
		{"unknown variant adds nothing", withVariant1(ep, "other"), "قسمت 1", 3},
		{"film dub", archivev1.Item{Kind: archivev1.KindFilm, Title: "Man", Year: 2020, Variant: archivev1.VariantDub}, "Man (2020) · دوبله", 1},
	}
	for _, c := range cases {
		p := place(c.it)
		if p.title != c.title || len(p.path) != c.folders {
			t.Errorf("%s: %q in %v, want %q in %d folders", c.name, p.title, p.path, c.title, c.folders)
		}
	}
	sub, dub := place(withVariant1(ep, archivev1.VariantSub)), place(withVariant1(ep, archivev1.VariantDub))
	if sub.path[2] != dub.path[2] || sub.path[1] != dub.path[1] {
		t.Errorf("both versions of an episode go in one season folder: %v %v", sub.path, dub.path)
	}
}

func withVariant1(it archivev1.Item, v string) archivev1.Item {
	it.Variant = v
	return it
}
