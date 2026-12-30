package webapp

import (
	"context"
	"net/http"
	"time"

	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/settings"
)

const ledgerPage = 20

type rowView struct {
	ID       int64     `json:"id"`
	Delta    int64     `json:"delta"`
	Currency string    `json:"currency"`
	After    int64     `json:"balance_after"`
	Label    string    `json:"label"`
	At       time.Time `json:"at"`
}

type walletView struct {
	Balances []balanceView `json:"balances"`
	Currency string        `json:"currency"`
	Topup    bool          `json:"topup"`
	MinTopup int64         `json:"min_topup"`
	Rows     []rowView     `json:"rows"`
	Next     int64         `json:"next_before"`
}

func (a *app) wallet(c *call) {
	out, err := a.walletOf(c)
	if err != nil {
		a.broken(c, "wallet", err)
		return
	}
	a.ok(c, out)
}

func (a *app) walletOf(c *call) (walletView, error) {
	out := walletView{Rows: []rowView{}}
	stored, err := a.Store.Settings(c.ctx)
	if err != nil {
		return out, err
	}
	cfg := settings.Parse(stored)
	out.MinTopup, out.Topup = cfg.MinTopup, cfg.CardNumber != "" || cfg.StarsRate > 0
	if out.Currency, err = a.Sales.PrimaryCurrency(c.ctx); err != nil {
		return out, err
	}
	if out.Balances, err = a.balances(c.ctx, c.user); err != nil {
		return out, err
	}
	rows, err := a.Store.WalletLedger(c.ctx, c.user, "", before(c), ledgerPage)
	if err != nil {
		return out, err
	}
	for _, x := range rows {
		out.Rows = append(out.Rows, rowView{ID: x.ID, Delta: x.Delta, Currency: x.Currency, After: x.BalanceAfter,
			Label: sales.LedgerLabel(c.ctx, x.Reason, x.Ref), At: x.At.UTC()})
	}
	if len(rows) == ledgerPage {
		out.Next = rows[len(rows)-1].ID
	}
	return out, nil
}

// trial is the bot's free trial; the bot delivers it in the chat too.
func (a *app) trial(c *call) {
	if !a.unlocked(c, true) {
		return
	}
	if !a.trials.Allow(userKey(c.user)) {
		a.fail(c, http.StatusTooManyRequests, "rate_limited")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), paidWait)
	defer cancel()
	c.ctx = ctx
	got, err := a.Sales.GiveTrial(ctx, c.user)
	if err != nil {
		a.refused(c, "trial", err)
		return
	}
	// read back for the location's name; the trial is made either way
	v, err := a.Sales.Own(ctx, c.user, got.Service.ID)
	if err != nil {
		a.Log.Warn("trial service not read back", "err", err)
		v = got.Service
	}
	a.ok(c, map[string]any{"service": a.serviceView(v)})
}
