package sales

// Where an account is made is decided here and only here: buying, moving,
// granting and the free trial all ask choose.

import (
	"context"
	"sort"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// target is one panel to try and the configs the account joins there.
type target struct {
	Panel   store.Panel
	Configs []store.Config
}

func (t target) refs() []string {
	out := make([]string, len(t.Configs))
	for i, c := range t.Configs {
		out[i] = c.Ref
	}
	return out
}

func (t target) ids() []int {
	out := make([]int, len(t.Configs))
	for i, c := range t.Configs {
		out[i] = c.ID
	}
	return out
}

// want says what an account is for. A zero category (a composed plan, a trial)
// takes only configs open to every category. automated leaves out manual
// panels, which hand out ready-made configs and cannot enforce limits.
type want struct {
	location, category int
	automated          bool
}

// pick narrows the offers of a location to what w can be made on.
func pick(offers []store.Offer, w want) []target {
	out := []target{}
	for _, o := range offers {
		if w.automated && o.Panel.Kind == panel.KindManual {
			continue
		}
		t := target{Panel: o.Panel}
		for _, c := range o.Configs {
			if c.Serves(w.category) {
				t.Configs = append(t.Configs, c)
			}
		}
		if len(t.Configs) == 0 {
			continue
		}
		// An older 3x-ui keeps one client in one inbound.
		if o.Panel.Kind == panel.KindXUI && !o.Panel.MultiInbound {
			t.Configs = t.Configs[:1]
		}
		out = append(out, t)
	}
	return out
}

// choose lists the targets for w, the panel an earlier try settled on (first,
// 0: none) before the others, then the least loaded.
func (s *Sales) choose(ctx context.Context, w want, first int) ([]target, error) {
	offers, err := s.st.Offers(ctx, w.location)
	if err != nil {
		return nil, err
	}
	out := pick(offers, w)
	load, err := s.st.PanelLoad(ctx)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Panel.ID, out[j].Panel.ID
		if (a == first) != (b == first) {
			return a == first
		}
		return load[a] < load[b]
	})
	return out, nil
}

// categoryOf is a product's category, 0 for none.
func categoryOf(p store.Product) int {
	if p.CategoryID == nil {
		return 0
	}
	return *p.CategoryID
}

// categoryOfService is the category a service was sold in; 0 for a composed
// plan or a product that is gone.
func (s *Sales) categoryOfService(ctx context.Context, v store.Service) (int, error) {
	if v.ProductID == 0 {
		return 0, nil
	}
	p, err := s.st.Product(ctx, v.ProductID)
	if err != nil {
		return 0, ignoreNotFound(err)
	}
	return categoryOf(p), nil
}
