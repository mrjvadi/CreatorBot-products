package webapp

import (
	"context"
	"errors"
	"net/http"
	"regexp"

	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

const (
	ordersPage = 20
	// keyPrefix keeps the app's idempotency keys apart from the bot's.
	keyPrefix = "app:"
)

var (
	orderKey = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
	coupon   = regexp.MustCompile(`^.{1,64}$`)
)

// newOrder is what the page asks for. It never says a price, save the amount
// of a top-up.
type newOrder struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"`
	Location int    `json:"location_id"`
	Product  int    `json:"product_id"`
	Service  int64  `json:"service_id"`
	GB       int    `json:"gb"`
	Days     int    `json:"days"`
	Amount   int64  `json:"amount"`
}

// purchases are the kinds the forced join holds back, as in the bot.
func purchase(kind string) bool { return kind == "buy" || kind == "custom" }

func (a *app) start(ctx context.Context, user int64, in newOrder) (store.Order, error) {
	key := keyPrefix + in.Key
	switch in.Kind {
	case "buy":
		return a.Sales.StartBuy(ctx, user, in.Product, in.Location, key)
	case "custom":
		return a.Sales.StartCustom(ctx, user, in.Location, in.GB, in.Days, key)
	case "renew":
		return a.Sales.StartRenew(ctx, user, in.Service, key)
	case "volume":
		return a.Sales.StartExtraVolume(ctx, user, in.Service, in.GB, key)
	case "days":
		return a.Sales.StartExtraDays(ctx, user, in.Service, in.Days, key)
	case "move":
		return a.Sales.StartMove(ctx, user, in.Service, in.Location, key)
	case "topup":
		currency, err := a.Sales.PrimaryCurrency(ctx)
		if err != nil {
			return store.Order{}, err
		}
		return a.Sales.StartTopup(ctx, user, in.Amount, currency, key)
	}
	return store.Order{}, store.ErrInvalid
}

// refusals are the answers to why something cannot be sold.
var refusals = []struct { //nolint:gochecknoglobals // a fixed table
	err    error
	status int
	code   string
}{
	{sales.ErrNotYours, http.StatusNotFound, "not_found"},
	{sales.ErrNoStock, http.StatusUnprocessableEntity, "no_stock"},
	{sales.ErrNotSold, http.StatusUnprocessableEntity, "not_sold"},
	{sales.ErrServiceEnded, http.StatusUnprocessableEntity, "service_ended"},
	{sales.ErrAmount, http.StatusUnprocessableEntity, "bad_amount"},
	{sales.ErrCardOff, http.StatusUnprocessableEntity, "card_off"},
	{sales.ErrStarsOff, http.StatusUnprocessableEntity, "stars_off"},
	{sales.ErrMethodOff, http.StatusUnprocessableEntity, "method_off"},
	{sales.ErrGatewayDown, http.StatusBadGateway, "gateway_down"},
	{sales.ErrPayBusy, http.StatusTooManyRequests, "pay_busy"},
	{sales.ErrBadHash, http.StatusUnprocessableEntity, "bad_hash"},
	{sales.ErrDuplicate, http.StatusConflict, "duplicate_receipt"},
	{sales.ErrTrialOff, http.StatusUnprocessableEntity, "trial_off"},
	{sales.ErrTrialFailed, http.StatusUnprocessableEntity, "trial_failed"},
	{store.ErrTrialUsed, http.StatusUnprocessableEntity, "trial_used"},
	{store.ErrInsufficient, http.StatusUnprocessableEntity, "insufficient"},
	{store.ErrNotFound, http.StatusNotFound, "not_found"},
	{store.ErrConflict, http.StatusConflict, "closed"},
	{store.ErrInvalid, http.StatusBadRequest, "bad_request"},
}

func (a *app) refused(c *call, what string, err error) {
	for _, r := range refusals {
		if errors.Is(err, r.err) {
			a.fail(c, r.status, r.code)
			return
		}
	}
	a.broken(c, what, err)
}

func (a *app) createOrder(c *call) {
	var in newOrder
	if !a.body(c, &in) {
		return
	}
	if !orderKey.MatchString(in.Key) {
		a.fail(c, http.StatusBadRequest, "bad_request")
		return
	}
	if purchase(in.Kind) && !a.unlocked(c, true) {
		return
	}
	if !a.newOrders.Allow(userKey(c.user)) {
		a.fail(c, http.StatusTooManyRequests, "rate_limited")
		return
	}
	o, err := a.start(c.ctx, c.user, in)
	if err != nil {
		a.refused(c, "new order", err)
		return
	}
	a.answerOrder(c, o)
}

// ownOrder is the {id} order of the caller; false: it was answered.
func (a *app) ownOrder(c *call) (store.Order, bool) {
	id, ok := a.id(c)
	if !ok {
		return store.Order{}, false
	}
	o, err := a.Store.Order(c.ctx, id)
	switch {
	case errors.Is(err, store.ErrNotFound), err == nil && o.UserID != c.user:
		a.fail(c, http.StatusNotFound, "not_found")
		return store.Order{}, false
	case err != nil:
		a.broken(c, "order", err)
		return store.Order{}, false
	}
	return o, true
}

func (a *app) view(c *call, o store.Order) (orderView, bool) {
	list, err := a.orderViews(c.ctx, c.user, []store.Order{o})
	if err != nil {
		a.broken(c, "order", err)
		return orderView{}, false
	}
	return list[0], true
}

func (a *app) answerOrder(c *call, o store.Order) {
	if v, ok := a.view(c, o); ok {
		a.ok(c, map[string]any{"order": v})
	}
}

func (a *app) order(c *call) {
	if o, ok := a.ownOrder(c); ok {
		a.answerOrder(c, o)
	}
}

func (a *app) orders(c *call) {
	list, err := a.Store.Orders(c.ctx, store.OrderFilter{User: c.user, Before: before(c), Limit: ordersPage})
	if err != nil {
		a.broken(c, "orders", err)
		return
	}
	views, err := a.orderViews(c.ctx, c.user, list)
	if err != nil {
		a.broken(c, "orders", err)
		return
	}
	var next int64
	if len(list) == ordersPage {
		next = list[len(list)-1].ID
	}
	a.ok(c, map[string]any{"orders": views, "next_before": next})
}

func (a *app) cancel(c *call) {
	o, ok := a.ownOrder(c)
	if !ok {
		return
	}
	if err := a.Store.CancelOrder(c.ctx, o.ID, c.user); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			err = store.ErrConflict // it is theirs, so it is no longer open
		}
		a.refused(c, "cancel", err)
		return
	}
	o.Status = store.OrderCancelled
	a.answerOrder(c, o)
}
