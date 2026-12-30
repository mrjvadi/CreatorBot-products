package sales_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestGuessingDiscountCodesIsStoppedAfterFiveWrongTries(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.member(7)
	if _, err := r.st.SaveDiscount(ctx, store.Discount{Code: "GOOD", Percent: 10, PerUser: 0, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	order := func(key string) int64 {
		o, _, err := r.st.CreateOrder(ctx, store.NewOrder{User: 7, Kind: store.KindBuy, Key: key, Amount: 1000, Currency: "IRT"})
		if err != nil {
			t.Fatal(err)
		}
		return o.ID
	}
	id := order("a")
	// parallel guesses cannot slip past the limit
	var mu sync.Mutex
	var wg sync.WaitGroup
	unknown, stopped := 0, 0
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.s.ApplyCode(ctx, id, 7, "nope")
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, store.ErrCodeUnknown):
				unknown++
			case errors.Is(err, store.ErrCodeTooMany):
				stopped++
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if unknown != store.MaxCodeTries || stopped != 20-store.MaxCodeTries {
		t.Fatal(unknown, stopped)
	}
	// even the right code waits, another customer does not
	if _, err := r.s.ApplyCode(ctx, id, 7, "GOOD"); !errors.Is(err, store.ErrCodeTooMany) {
		t.Fatal(err)
	}
	r.member(8)
	other, _, _ := r.st.CreateOrder(ctx, store.NewOrder{User: 8, Kind: store.KindBuy, Key: "b", Amount: 1000, Currency: "IRT"})
	if _, err := r.s.ApplyCode(ctx, other.ID, 8, "GOOD"); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(store.CodeTryWindow + time.Second)
	if _, err := r.s.ApplyCode(ctx, id, 7, "GOOD"); err != nil {
		t.Fatal(err)
	}
}

func TestARightCodeAndAChangedOrderAreNotCountedAsGuesses(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.member(7)
	if _, err := r.st.SaveDiscount(ctx, store.Discount{Code: "GOOD", Percent: 10, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	for range 12 { // an order that is not open is not a guess
		if _, err := r.s.ApplyCode(ctx, 999, 7, "GOOD"); errors.Is(err, store.ErrCodeTooMany) {
			t.Fatal("counted")
		}
	}
}

func (r *rig) member(id int64) {
	r.t.Helper()
	if _, _, err := r.st.EnsureUser(context.Background(), id, ""); err != nil {
		r.t.Fatal(err)
	}
}
