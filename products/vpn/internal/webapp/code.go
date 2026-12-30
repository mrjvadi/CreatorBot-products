package webapp

import (
	"errors"
	"net/http"
	"strings"

	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// applyCode replaces the pending order by one carrying the discount code.
func (a *app) applyCode(c *call) {
	var in struct {
		Code string `json:"code"`
	}
	o, ok := a.ownOrder(c)
	if !ok || !a.body(c, &in) {
		return
	}
	code := strings.TrimSpace(in.Code)
	switch {
	case !a.On(c.ctx, switches.Discounts().Key):
		a.fail(c, http.StatusUnprocessableEntity, "discounts_off")
		return
	case !coupon.MatchString(code):
		a.fail(c, http.StatusBadRequest, "bad_request")
		return
	case o.Status != store.OrderPending:
		a.fail(c, http.StatusConflict, "closed")
		return
	}
	got, err := a.Sales.ApplyCode(c.ctx, o.ID, c.user, code)
	switch {
	case err == nil:
		a.answerOrder(c, got)
	case store.IsCodeRefusal(err), errors.Is(err, store.ErrCodeTooMany):
		a.fail(c, http.StatusUnprocessableEntity, strings.ReplaceAll(sales.CodeRefusal(err), ".", "_"))
	default:
		a.refused(c, "discount code", err)
	}
}
