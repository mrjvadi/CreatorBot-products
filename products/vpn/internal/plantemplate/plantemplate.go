// Package plantemplate is the fixed list of plan sizes a shop can be filled
// with. It carries no prices: the admin gives the price per gigabyte.
package plantemplate

import (
	"context"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/vpn/internal/lang"
)

// Days is the length of every template.
const Days = 30

// Template is one size on offer.
type Template struct {
	GB   int
	Days int
}

// All lists the templates, smallest first.
func All() []Template {
	sizes := []int{1, 2, 5, 10, 20, 30, 50, 100, 200}
	out := make([]Template, len(sizes))
	for i, gb := range sizes {
		out[i] = Template{GB: gb, Days: Days}
	}
	return out
}

// ByGB finds the template of a size.
func ByGB(gb int) (Template, bool) {
	for _, t := range All() {
		if t.GB == gb {
			return t, true
		}
	}
	return Template{}, false
}

// Title is the product title a template is imported under; importing a title
// that exists is skipped.
func (t Template) Title(ctx context.Context) string {
	p := lang.Printer(ctx)
	return p.T("value.template_title", kitlang.V{"gb": p.Int(int64(t.GB)), "days": p.Int(int64(t.Days))})
}
