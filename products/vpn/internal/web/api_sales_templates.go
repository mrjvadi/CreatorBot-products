package web

import (
	"context"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/plantemplate"
	"github.com/mrjvadi/products/vpn/internal/pricing"
	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

type templateView struct {
	GB    int    `json:"gb"`
	Days  int    `json:"days"`
	Title string `json:"title"`
}

func (h *Handler) listTemplates(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Catalog) {
		return
	}
	out := []templateView{}
	for _, t := range plantemplate.All() {
		out = append(out, templateView{t.GB, t.Days, t.Title(panelCtx(w, r.Context()))})
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

type templateImport struct {
	GB          []int  `json:"gb"` // the rows picked
	CategoryID  *int   `json:"category_id"`
	LocationIDs []int  `json:"location_ids"`
	PricePerGB  int64  `json:"price_per_gb_minor"`
	Currency    string `json:"currency"`
}

// products turns the picked rows into ordinary products priced by volume.
func (b templateImport) products(ctx context.Context, w http.ResponseWriter) ([]store.ProductInput, bool) {
	switch {
	case len(b.GB) == 0 || len(b.GB) > len(plantemplate.All()):
		badField(w, "gb", lang.M("web.templates.pick"))
	case b.PricePerGB <= 0 || b.PricePerGB > settings.MaxUnitPrice:
		badField(w, "price_per_gb_minor", lang.M("web.templates.price"))
	case !currencyRe.MatchString(strings.TrimSpace(b.Currency)):
		badField(w, "currency", lang.M("web.catalog.bad_currency"))
	default:
		return b.rows(ctx, w)
	}
	return nil, false
}

func (b templateImport) rows(ctx context.Context, w http.ResponseWriter) ([]store.ProductInput, bool) {
	out := make([]store.ProductInput, 0, len(b.GB))
	for i, gb := range b.GB {
		t, ok := plantemplate.ByGB(gb)
		if !ok {
			badField(w, "gb", lang.M("web.templates.unknown_volume"))
			return nil, false
		}
		volume := t.GB
		out = append(out, store.ProductInput{CategoryID: b.CategoryID, Title: t.Title(ctx), VolumeGB: &volume, Days: t.Days,
			PriceMinor: pricing.Custom(t.GB, 0, b.PricePerGB, 0), Currency: strings.TrimSpace(b.Currency), Visible: true,
			Sort: i, LocationIDs: b.LocationIDs})
	}
	return out, true
}

func (h *Handler) importTemplates(w http.ResponseWriter, r *http.Request) {
	var b templateImport
	if !h.require(w, r, admin.Catalog) || !decode(w, r, &b) {
		return
	}
	in, ok := b.products(panelCtx(w, r.Context()), w)
	if !ok {
		return
	}
	created, skipped, err := h.Store.ImportProducts(r.Context(), in)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "product.import", "products", map[string]any{"created": created, "skipped": len(skipped),
		"price_per_gb_minor": b.PricePerGB, "currency": b.Currency})
	panelapi.Reply(w, http.StatusCreated, map[string]any{"created": ints(created), "skipped": panelapi.List(skipped)})
}
