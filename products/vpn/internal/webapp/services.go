package webapp

import (
	"errors"
	"net/http"

	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

type priceView struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
}

type placeView struct {
	ID    int    `json:"id"`
	Label string `json:"label"`
}

type extrasView struct {
	Currency string `json:"currency"`
	GBPrice  int64  `json:"gb_price"`
	DayPrice int64  `json:"day_price"`
	MoveFee  int64  `json:"move_fee"`
	Volumes  []int  `json:"volume_options"`
	Days     []int  `json:"day_options"`
}

type cardView struct {
	serviceView
	Account string      `json:"account"`
	Actions []string    `json:"actions"`
	Renew   *priceView  `json:"renew"`
	Extras  extrasView  `json:"extras"`
	MoveTo  []placeView `json:"move_locations"`
}

// own is the {id} service of the caller; false: it was answered.
func (a *app) own(c *call) (store.Service, bool) {
	id, ok := a.id(c)
	if !ok {
		return store.Service{}, false
	}
	v, err := a.Sales.Own(c.ctx, c.user, id)
	switch {
	case errors.Is(err, sales.ErrNotYours):
		a.fail(c, http.StatusNotFound, "not_found")
		return v, false
	case err != nil:
		a.broken(c, "service", err)
		return v, false
	}
	return v, true
}

func (a *app) service(c *call) {
	v, ok := a.own(c)
	if !ok {
		return
	}
	t, err := a.Sales.TermsOf(c.ctx, v)
	if err != nil {
		a.broken(c, "service terms", err)
		return
	}
	out := cardView{serviceView: a.serviceView(v), Account: v.Username, Actions: t.Actions, MoveTo: []placeView{},
		Extras: extrasView{Currency: v.Currency, GBPrice: t.GBPrice, DayPrice: t.DayPrice, MoveFee: t.MoveFee,
			Volumes: sales.VolumeOptions, Days: sales.DayOptions}}
	if t.Renew != nil {
		out.Renew = &priceView{t.Renew.Amount, t.Renew.Currency}
	}
	for _, l := range t.MoveTo {
		out.MoveTo = append(out.MoveTo, placeView{l.ID, l.Label})
	}
	a.ok(c, out)
}
