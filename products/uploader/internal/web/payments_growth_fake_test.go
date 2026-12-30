package web

import (
	"context"
	"time"

	"github.com/mrjvadi/products/kit/discount"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// The discount half of payment.Store: the fake sells without codes.

func (f *payFake) ItemPrice(context.Context, pay.Kind, int64, int64, string) (int64, pay.Currency, error) {
	return 0, "", store.ErrNotFound
}

func (f *payFake) CreateDiscountedPayment(context.Context, int64, pay.Subject, pay.Method, string, time.Time) (store.Payment, error) {
	return store.Payment{}, discount.ErrUnknown
}

func (f *payFake) HeldPayments(context.Context, int64, int, time.Time) ([]store.Payment, error) {
	return nil, nil
}

func (f *payFake) HasLiveDiscount(context.Context, time.Time) (bool, error) { return false, nil }

func (f *payFake) Quote(context.Context, discount.Ref, discount.Order, time.Time) (discount.Quote, error) {
	return discount.Quote{}, discount.ErrUnknown
}

func (f *payFake) Try(_ context.Context, _ int64, _ time.Time, look func() error) error {
	return look()
}

func (f *payFake) Select(context.Context, int64, string, int) error { return nil }

func (f *payFake) Selected(context.Context, int64, string) (int, error) { return 0, nil }

func (f *payFake) SettingsByKeys(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (f *payFake) AwaitingProof(context.Context, int64, []string, time.Time) (store.Payment, error) {
	return store.Payment{}, store.ErrNotFound
}

func (f *payFake) DeclineProof(context.Context, int64) error  { return nil }
func (f *payFake) AskProofAgain(context.Context, int64) error { return nil }
