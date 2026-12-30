package webapp

import (
	"context"
	"net/http"
	"slices"
	"time"

	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	homeServices = 10
	homeOrders   = 5
	mostServices = 200
	// waitingFor is how long an unpaid order is offered to be continued.
	waitingFor = 24 * time.Hour
)

type balanceView struct {
	Currency string `json:"currency"`
	Amount   int64  `json:"amount"`
}

func (a *app) balances(ctx context.Context, user int64) ([]balanceView, error) {
	out := []balanceView{}
	all, err := a.Store.WalletBalances(ctx, user)
	for currency, amount := range all {
		out = append(out, balanceView{currency, amount})
	}
	slices.SortFunc(out, func(x, y balanceView) int {
		if x.Currency < y.Currency {
			return -1
		}
		return 1
	})
	return out, err
}

type homeView struct {
	Balances     []balanceView `json:"balances"`
	Services     []serviceView `json:"services"`
	Orders       []orderView   `json:"orders"`
	Announcement string        `json:"announcement"`
	Trial        bool          `json:"trial"`
}

func (a *app) home(c *call) {
	if !a.unlocked(c, false) {
		return
	}
	out, err := a.homeOf(c)
	if err != nil {
		a.broken(c, "home", err)
		return
	}
	a.ok(c, out)
}

func (a *app) homeOf(c *call) (homeView, error) {
	var out homeView
	stored, err := a.Store.Settings(c.ctx)
	if err != nil {
		return out, err
	}
	out.Announcement = settings.Parse(stored).Announcement.Shown(a.Now())
	if out.Trial, err = a.Sales.TrialOpen(c.ctx, c.user); err != nil {
		return out, err
	}
	if out.Balances, err = a.balances(c.ctx, c.user); err != nil {
		return out, err
	}
	list, err := a.Store.Services(c.ctx, store.ServiceFilter{User: c.user, Limit: mostServices})
	if err != nil {
		return out, err
	}
	out.Services = a.inUse(list, homeServices)
	waiting, err := a.waiting(c.ctx, c.user)
	if err != nil {
		return out, err
	}
	out.Orders, err = a.orderViews(c.ctx, c.user, waiting)
	return out, err
}

// waiting are the paid orders not done yet and the recent unpaid ones.
func (a *app) waiting(ctx context.Context, user int64) ([]store.Order, error) {
	paid, err := a.Store.Orders(ctx, store.OrderFilter{User: user, Status: store.OrderPaid, Limit: homeOrders})
	if err != nil {
		return nil, err
	}
	open, err := a.Store.Orders(ctx, store.OrderFilter{User: user, Status: store.OrderPending, Limit: homeOrders})
	if err != nil {
		return nil, err
	}
	for _, o := range open {
		if a.Now().Sub(o.CreatedAt) < waitingFor {
			paid = append(paid, o)
		}
	}
	return paid[:min(len(paid), homeOrders)], nil
}

func (a *app) services(c *call) {
	list, err := a.Store.Services(c.ctx, store.ServiceFilter{User: c.user, Limit: mostServices})
	if err != nil {
		a.broken(c, "services", err)
		return
	}
	a.write(c, http.StatusOK, map[string]any{"services": a.serviceViews(list)})
}
