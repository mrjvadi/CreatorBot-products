package webapp

import (
	"context"
	"time"

	"github.com/mrjvadi/products/kit/payments"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

type methodView struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	Note  string `json:"note"`
}

type paymentView struct {
	ID         int64  `json:"id"`
	Code       string `json:"code"`
	Method     string `json:"method"`
	Status     string `json:"status"`
	HasReceipt bool   `json:"has_receipt"`
	Stars      int64  `json:"stars"`
}

type orderView struct {
	ID          int64        `json:"id"`
	Code        string       `json:"code"`
	Kind        string       `json:"kind"`
	Title       string       `json:"title"`
	Amount      int64        `json:"amount"`
	BaseAmount  int64        `json:"base_amount"`
	Discount    int64        `json:"discount"`
	Coupon      string       `json:"discount_code"`
	Currency    string       `json:"currency"`
	Status      string       `json:"status"`
	ServiceID   *int64       `json:"service_id"`
	CreatedAt   time.Time    `json:"created_at"`
	Balance     int64        `json:"balance"`
	CodeOffered bool         `json:"code_offered"`
	Methods     []methodView `json:"methods"`
	Payment     *paymentView `json:"payment"`
}

// orderViews draws orders of one user; the caller has checked they are theirs.
func (a *app) orderViews(ctx context.Context, user int64, list []store.Order) ([]orderView, error) {
	out := []orderView{}
	ids := make([]int64, len(list))
	for i, o := range list {
		ids[i] = o.ID
	}
	payments, err := a.Store.LatestPayments(ctx, user, ids)
	if err != nil {
		return out, err
	}
	for _, o := range list {
		v, err := a.orderView(ctx, user, o)
		if err != nil {
			return out, err
		}
		if p, ok := payments[o.ID]; ok {
			v.Code = p.Code
			v.Payment = &paymentView{ID: p.ID, Code: p.Code, Method: p.Kind, Status: p.Status, HasReceipt: proven(p), Stars: p.Stars}
		}
		out = append(out, v)
	}
	return out, nil
}

func (a *app) orderView(ctx context.Context, user int64, o store.Order) (orderView, error) {
	v := orderView{ID: o.ID, Kind: o.Kind, Title: sales.OrderTitle(ctx, a.Words, o), Amount: o.Amount, BaseAmount: o.BaseAmount,
		Discount: o.Discount, Coupon: o.DiscountCode, Currency: o.Currency, Status: o.Status, CreatedAt: o.CreatedAt.UTC(),
		Methods: []methodView{}}
	if o.ServiceID != 0 {
		v.ServiceID = &o.ServiceID
	}
	var err error
	if v.Balance, err = a.Store.WalletBalance(ctx, user, o.Currency); err != nil {
		return v, err
	}
	if o.Status != store.OrderPending {
		return v, nil
	}
	if v.Methods, err = a.methods(ctx, o); err != nil {
		return v, err
	}
	if a.On(ctx, switches.Discounts().Key) {
		v.CodeOffered, err = a.Sales.CodeOffered(ctx, o)
	}
	return v, err
}

// proven: the payer sent their proof, a receipt or a transaction hash.
func proven(p store.Payment) bool {
	byHash := (p.Kind == payments.KindTON || p.Kind == payments.KindTRON) && p.Reference != ""
	return p.ReceiptFile != "" || byHash
}
