package webapp

import (
	"context"

	"github.com/mrjvadi/products/vpn/internal/switches"
)

type productView struct {
	ID        int    `json:"id"`
	Title     string `json:"title"`
	VolumeGB  *int   `json:"volume_gb"`
	Days      int    `json:"days"`
	UserLimit int    `json:"user_limit"`
	Price     int64  `json:"price"`
	Currency  string `json:"currency"`
}

type locationView struct {
	ID       int           `json:"id"`
	Label    string        `json:"label"`
	Custom   bool          `json:"custom"`
	Products []productView `json:"products"`
}

type customView struct {
	GBMin    int    `json:"gb_min"`
	GBMax    int    `json:"gb_max"`
	DaysMin  int    `json:"days_min"`
	DaysMax  int    `json:"days_max"`
	GBPrice  int64  `json:"gb_price"`
	DayPrice int64  `json:"day_price"`
	Currency string `json:"currency"`
}

type catalogView struct {
	Currency  string         `json:"currency"`
	Discounts bool           `json:"discounts"`
	Locations []locationView `json:"locations"`
	Custom    *customView    `json:"custom"`
}

func (a *app) catalog(c *call) {
	if !a.unlocked(c, true) {
		return
	}
	out, err := a.catalogOf(c.ctx)
	if err != nil {
		a.broken(c, "catalog", err)
		return
	}
	a.ok(c, out)
}

func (a *app) catalogOf(ctx context.Context) (catalogView, error) {
	out := catalogView{Locations: []locationView{}, Discounts: a.On(ctx, switches.Discounts().Key)}
	var err error
	if out.Currency, err = a.Sales.PrimaryCurrency(ctx); err != nil {
		return out, err
	}
	plan, active, err := a.Sales.CustomPlan(ctx)
	if err != nil {
		return out, err
	}
	if active {
		out.Custom = &customView{GBMin: plan.GBMin, GBMax: plan.GBMax, DaysMin: plan.DaysMin, DaysMax: plan.DaysMax,
			GBPrice: plan.GBPrice, DayPrice: plan.DayPrice, Currency: out.Currency}
	}
	locations, err := a.Sales.Locations(ctx)
	if err != nil {
		return out, err
	}
	for _, l := range locations {
		v, err := a.locationOf(ctx, l.ID, l.Label, active)
		if err != nil {
			return out, err
		}
		if v.Custom || len(v.Products) > 0 {
			out.Locations = append(out.Locations, v)
		}
	}
	return out, nil
}

func (a *app) locationOf(ctx context.Context, id int, label string, composed bool) (locationView, error) {
	v := locationView{ID: id, Label: label, Products: []productView{}}
	products, err := a.Sales.ProductsAt(ctx, id)
	if err != nil {
		return v, err
	}
	for _, p := range products {
		v.Products = append(v.Products, productView{ID: p.ID, Title: p.Title, VolumeGB: p.VolumeGB, Days: p.Days,
			UserLimit: p.UserLimit, Price: p.PriceMinor, Currency: p.Currency})
	}
	if composed {
		v.Custom, err = a.Sales.ComposableAt(ctx, id)
	}
	return v, err
}
