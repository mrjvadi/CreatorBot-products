package web

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/mrjvadi/products/kit/panelapi"
	"github.com/mrjvadi/products/vpn/internal/admin"
	"github.com/mrjvadi/products/vpn/internal/lang"
	"github.com/mrjvadi/products/vpn/internal/naming"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func idTarget(kind string, id int) string { return fmt.Sprintf("%s:%d", kind, id) }

func idTarget64(kind string, id int64) string { return fmt.Sprintf("%s:%d", kind, id) }

// ints returns s, or an empty list, so the JSON is [] and never null.
func ints(s []int) []int { return panelapi.List(s) }

// ── locations ──────────────────────────────────────────────────────────────

type locationView struct {
	ID       int    `json:"id"`
	Label    string `json:"label"`
	Sort     int    `json:"sort"`
	Visible  bool   `json:"visible"`
	PanelIDs []int  `json:"panel_ids"`
}

func viewLocation(l store.Location) locationView {
	return locationView{l.ID, l.Label, l.Sort, l.Visible, ints(l.PanelIDs)}
}

type locationBody struct {
	Label    string `json:"label"`
	Sort     int    `json:"sort"`
	Visible  bool   `json:"visible"`
	PanelIDs []int  `json:"panel_ids"`
}

func (b locationBody) input(w http.ResponseWriter) (store.LocationInput, bool) {
	label := strings.TrimSpace(b.Label)
	if naming.CheckLabel(label, 64) != nil {
		badField(w, "label", lang.M("web.catalog.bad_location"))
		return store.LocationInput{}, false
	}
	return store.LocationInput{Label: label, Sort: b.Sort, Visible: b.Visible, PanelIDs: b.PanelIDs}, true
}

func (h *Handler) listLocations(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Catalog) {
		return
	}
	ls, err := h.Store.Locations(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]locationView, 0, len(ls))
	for _, l := range ls {
		out = append(out, viewLocation(l))
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) createLocation(w http.ResponseWriter, r *http.Request) {
	var b locationBody
	if !h.require(w, r, admin.Catalog) || !decode(w, r, &b) {
		return
	}
	in, ok := b.input(w)
	if !ok {
		return
	}
	l, err := h.Store.CreateLocation(r.Context(), in)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "location.create", idTarget("location", l.ID), map[string]any{"label": l.Label})
	panelapi.Reply(w, http.StatusCreated, map[string]any{"location": viewLocation(l)})
}

func (h *Handler) updateLocation(w http.ResponseWriter, r *http.Request) {
	var b locationBody
	if !h.require(w, r, admin.Catalog) {
		return
	}
	id, ok := pathID(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	in, ok := b.input(w)
	if !ok {
		return
	}
	l, err := h.Store.UpdateLocation(r.Context(), id, in)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "location.update", idTarget("location", l.ID), map[string]any{"label": l.Label, "visible": l.Visible})
	panelapi.Reply(w, http.StatusOK, map[string]any{"location": viewLocation(l)})
}

func (h *Handler) deleteLocation(w http.ResponseWriter, r *http.Request) {
	h.remove(w, r, "location", h.Store.DeleteLocation)
}

// remove deletes by the {id} path value and audits it.
func (h *Handler) remove(w http.ResponseWriter, r *http.Request, kind string, del func(ctx context.Context, id int) error) {
	if !h.require(w, r, admin.Catalog) {
		return
	}
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := del(r.Context(), id); err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, kind+".delete", idTarget(kind, id), nil)
	panelapi.Reply(w, http.StatusOK, map[string]bool{"ok": true})
}

// ── categories ─────────────────────────────────────────────────────────────

type categoryView struct {
	ID      int    `json:"id"`
	Title   string `json:"title"`
	Sort    int    `json:"sort"`
	Visible bool   `json:"visible"`
}

type categoryBody struct {
	Title   string `json:"title"`
	Sort    int    `json:"sort"`
	Visible bool   `json:"visible"`
}

func (b categoryBody) input(w http.ResponseWriter) (store.CategoryInput, bool) {
	title := strings.TrimSpace(b.Title)
	if title == "" || len([]rune(title)) > 64 {
		badField(w, "title", lang.M("web.catalog.bad_category"))
		return store.CategoryInput{}, false
	}
	return store.CategoryInput{Title: title, Sort: b.Sort, Visible: b.Visible}, true
}

func (h *Handler) listCategories(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Catalog) {
		return
	}
	cs, err := h.Store.Categories(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]categoryView, 0, len(cs))
	for _, c := range cs {
		out = append(out, categoryView(c))
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) createCategory(w http.ResponseWriter, r *http.Request) {
	var b categoryBody
	if !h.require(w, r, admin.Catalog) || !decode(w, r, &b) {
		return
	}
	in, ok := b.input(w)
	if !ok {
		return
	}
	c, err := h.Store.CreateCategory(r.Context(), in)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "category.create", idTarget("category", c.ID), map[string]any{"title": c.Title})
	panelapi.Reply(w, http.StatusCreated, map[string]any{"category": categoryView(c)})
}

func (h *Handler) updateCategory(w http.ResponseWriter, r *http.Request) {
	var b categoryBody
	if !h.require(w, r, admin.Catalog) {
		return
	}
	id, ok := pathID(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	in, ok := b.input(w)
	if !ok {
		return
	}
	c, err := h.Store.UpdateCategory(r.Context(), id, in)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "category.update", idTarget("category", c.ID), map[string]any{"title": c.Title, "visible": c.Visible})
	panelapi.Reply(w, http.StatusOK, map[string]any{"category": categoryView(c)})
}

func (h *Handler) deleteCategory(w http.ResponseWriter, r *http.Request) {
	h.remove(w, r, "category", h.Store.DeleteCategory)
}

// ── products ───────────────────────────────────────────────────────────────

type productView struct {
	ID          int    `json:"id"`
	CategoryID  *int   `json:"category_id"`
	Title       string `json:"title"`
	VolumeGB    *int   `json:"volume_gb"`
	Days        int    `json:"days"`
	PriceMinor  int64  `json:"price_minor"`
	Currency    string `json:"currency"`
	UserLimit   int    `json:"user_limit"`
	Visible     bool   `json:"visible"`
	Sort        int    `json:"sort"`
	LocationIDs []int  `json:"location_ids"`
}

func viewProduct(p store.Product) productView {
	return productView{p.ID, p.CategoryID, p.Title, p.VolumeGB, p.Days, p.PriceMinor, p.Currency, p.UserLimit,
		p.Visible, p.Sort, ints(p.LocationIDs)}
}

type productBody struct {
	CategoryID  *int   `json:"category_id"`
	Title       string `json:"title"`
	VolumeGB    *int   `json:"volume_gb"` // null: unlimited traffic
	Days        int    `json:"days"`
	PriceMinor  int64  `json:"price_minor"`
	Currency    string `json:"currency"`
	UserLimit   int    `json:"user_limit"`
	Visible     bool   `json:"visible"`
	Sort        int    `json:"sort"`
	LocationIDs []int  `json:"location_ids"`
}

var currencyRe = regexp.MustCompile(`^[A-Z]{3,5}$`)

func (b productBody) input(w http.ResponseWriter) (store.ProductInput, bool) {
	title := strings.TrimSpace(b.Title)
	switch {
	case title == "" || len([]rune(title)) > 96:
		badField(w, "title", lang.M("web.catalog.bad_product_title"))
	case b.VolumeGB != nil && (*b.VolumeGB < 1 || *b.VolumeGB > 100000):
		badField(w, "volume_gb", lang.M("web.catalog.bad_volume"))
	case b.Days < 1 || b.Days > 3650:
		badField(w, "days", lang.M("web.catalog.bad_days"))
	case b.PriceMinor < 0:
		badField(w, "price_minor", lang.M("web.catalog.bad_price"))
	case !currencyRe.MatchString(b.Currency):
		badField(w, "currency", lang.M("web.catalog.bad_currency"))
	case b.UserLimit < 0 || b.UserLimit > 1000:
		badField(w, "user_limit", lang.M("web.catalog.bad_user_limit"))
	default:
		return store.ProductInput{CategoryID: b.CategoryID, Title: title, VolumeGB: b.VolumeGB, Days: b.Days,
			PriceMinor: b.PriceMinor, Currency: b.Currency, UserLimit: b.UserLimit, Visible: b.Visible, Sort: b.Sort,
			LocationIDs: b.LocationIDs}, true
	}
	return store.ProductInput{}, false
}

func (h *Handler) listProducts(w http.ResponseWriter, r *http.Request) {
	if !h.require(w, r, admin.Catalog) {
		return
	}
	ps, err := h.Store.Products(r.Context())
	if err != nil {
		h.storeErr(w, err)
		return
	}
	out := make([]productView, 0, len(ps))
	for _, p := range ps {
		out = append(out, viewProduct(p))
	}
	panelapi.Reply(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) createProduct(w http.ResponseWriter, r *http.Request) {
	var b productBody
	if !h.require(w, r, admin.Catalog) || !decode(w, r, &b) {
		return
	}
	in, ok := b.input(w)
	if !ok {
		return
	}
	p, err := h.Store.CreateProduct(r.Context(), in)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "product.create", idTarget("product", p.ID), map[string]any{"title": p.Title, "price_minor": p.PriceMinor, "currency": p.Currency})
	panelapi.Reply(w, http.StatusCreated, map[string]any{"product": viewProduct(p)})
}

func (h *Handler) updateProduct(w http.ResponseWriter, r *http.Request) {
	var b productBody
	if !h.require(w, r, admin.Catalog) {
		return
	}
	id, ok := pathID(w, r)
	if !ok || !decode(w, r, &b) {
		return
	}
	in, ok := b.input(w)
	if !ok {
		return
	}
	p, err := h.Store.UpdateProduct(r.Context(), id, in)
	if err != nil {
		h.storeErr(w, err)
		return
	}
	h.audit(r, "product.update", idTarget("product", p.ID), map[string]any{"title": p.Title, "price_minor": p.PriceMinor, "currency": p.Currency, "visible": p.Visible})
	panelapi.Reply(w, http.StatusOK, map[string]any{"product": viewProduct(p)})
}

func (h *Handler) deleteProduct(w http.ResponseWriter, r *http.Request) {
	h.remove(w, r, "product", h.Store.DeleteProduct)
}
