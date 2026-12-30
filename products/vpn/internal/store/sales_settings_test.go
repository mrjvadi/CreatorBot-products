package store_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/settings"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func openBuy(t *testing.T, s *store.Store, user int64, key string, amount int64) store.Order {
	t.Helper()
	ctx := context.Background()
	if _, _, err := s.EnsureUser(ctx, user, ""); err != nil {
		t.Fatal(err)
	}
	o, _, err := s.CreateOrder(ctx, store.NewOrder{User: user, Kind: store.KindBuy, Key: key, Amount: amount, Currency: "IRT"})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func code(t *testing.T, s *store.Store, d store.Discount) store.Discount {
	t.Helper()
	d.Enabled = true
	out, err := s.SaveDiscount(context.Background(), d)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func used(t *testing.T, s *store.Store) int {
	t.Helper()
	list, err := s.Discounts(context.Background())
	if err != nil || len(list) != 1 {
		t.Fatal(list, err)
	}
	return list[0].Used
}

func TestFiftyConcurrentOrdersTakeExactlyTheUsesOfACode(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	code(t, s, store.Discount{Code: "ten", Percent: 10, MaxUses: 10, PerUser: 1})
	orders := make([]store.Order, 50)
	for i := range orders {
		orders[i] = openBuy(t, s, int64(100+i), fmt.Sprint("k", i), 999)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	won, refused := 0, 0
	for _, o := range orders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.DiscountOrder(ctx, o.ID, o.UserID, "Ten", time.Now())
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil && got.Amount == 900 && got.Discount == 99 && got.BaseAmount == 999 && got.DiscountCode == "TEN":
				won++
			case errors.Is(err, store.ErrCodeUsedUp):
				refused++
			default:
				t.Error(got, err)
			}
		}()
	}
	wg.Wait()
	if won != 10 || refused != 40 || used(t, s) != 10 {
		t.Fatalf("won %d refused %d used %d", won, refused, used(t, s))
	}
}

func TestOneCustomerGetsACodeOnlyAsOftenAsAllowedAndAnEndedOrderGivesTheUseBackOnce(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	code(t, s, store.Discount{Code: "ONCE", Amount: 300, Currency: "IRT", PerUser: 1})
	const user = int64(3_000_000_000)
	first, err := s.DiscountOrder(ctx, openBuy(t, s, user, "a", 1000).ID, user, "once", time.Now())
	if err != nil || first.Amount != 700 {
		t.Fatal(first, err)
	}
	// an abandoned attempt does not eat the allowance: the new one replaces it
	second, err := s.DiscountOrder(ctx, openBuy(t, s, user, "b", 1000).ID, user, "once", time.Now())
	if err != nil || used(t, s) != 1 {
		t.Fatal(err, used(t, s))
	}
	if o, _ := s.Order(ctx, first.ID); o.Status != store.OrderCancelled {
		t.Fatal(o.Status)
	}
	// once spent, the use stays spent
	if err := s.CancelOrder(ctx, second.ID, user); err != nil || used(t, s) != 0 {
		t.Fatal(err, used(t, s))
	}
	if err := s.CancelOrder(ctx, second.ID, user); !errors.Is(err, store.ErrNotFound) || used(t, s) != 0 {
		t.Fatal("released twice", err)
	}
	third, err := s.DiscountOrder(ctx, openBuy(t, s, user, "c", 1000).ID, user, "ONCE", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, s.Pool(), `update orders set status = 'paid' where status = 'pending' and discount_code = 'ONCE'`)
	mustExec(t, s.Pool(), `update orders set status = 'fulfilled' where status = 'paid'`)
	if _, err := s.DiscountOrder(ctx, openBuy(t, s, user, "d", 1000).ID, user, "once", time.Now()); !errors.Is(err, store.ErrCodePerUser) {
		t.Fatal("a fulfilled order gave its use back", third.ID, err)
	}
	if err := s.DeleteDiscount(ctx, 1); !errors.Is(err, store.ErrConflict) {
		t.Fatal("a used code was deleted", err)
	}
}

func TestACodeIsRefusedWhenItDoesNotApply(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	past := time.Now().Add(-time.Hour)
	code(t, s, store.Discount{Code: "OLD", Percent: 10, ExpiresAt: &past})
	code(t, s, store.Discount{Code: "BIG", Percent: 10, MinOrder: 5000, Currency: "IRT"})
	code(t, s, store.Discount{Code: "USD", Amount: 5, Currency: "USD"})
	off := code(t, s, store.Discount{Code: "OFF", Percent: 10})
	off.Enabled = false
	if _, err := s.SaveDiscount(ctx, off); err != nil {
		t.Fatal(err)
	}
	o := openBuy(t, s, 7, "a", 1000)
	for c, want := range map[string]error{"OLD": store.ErrCodeUnknown, "OFF": store.ErrCodeUnknown, "NOPE": store.ErrCodeUnknown,
		"BIG": store.ErrCodeMinOrder, "USD": store.ErrCodeNotHere} {
		if _, err := s.DiscountOrder(ctx, o.ID, 7, c, time.Now()); !errors.Is(err, want) {
			t.Error(c, err)
		}
	}
	// a top-up never takes a code, and nobody discounts another's order
	code(t, s, store.Discount{Code: "ALL", Percent: 100})
	top, _, _ := s.CreateOrder(ctx, store.NewOrder{User: 7, Kind: store.KindTopup, Key: "t", Amount: 1000, Currency: "IRT"})
	if _, err := s.DiscountOrder(ctx, top.ID, 7, "ALL", time.Now()); !errors.Is(err, store.ErrCodeNotHere) {
		t.Fatal(err)
	}
	if _, err := s.DiscountOrder(ctx, o.ID, 8, "ALL", time.Now()); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	free, err := s.DiscountOrder(ctx, o.ID, 7, "ALL", time.Now())
	if err != nil || free.Amount != 0 || free.Discount != 1000 {
		t.Fatal(free, err)
	}
	if _, err := storetest.OpenPayment(ctx, s, free.ID, 7); !errors.Is(err, store.ErrInvalid) {
		t.Fatal("a free order was offered a card payment", err)
	}
}

func TestAbandonedDiscountOrdersExpireUnlessAReceiptWaits(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	code(t, s, store.Discount{Code: "CC", Percent: 10})
	idle, err := s.DiscountOrder(ctx, openBuy(t, s, 7, "a", 1000).ID, 7, "CC", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	waiting, err := s.DiscountOrder(ctx, openBuy(t, s, 8, "b", 1000).ID, 8, "CC", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	p, err := storetest.OpenPayment(ctx, s, waiting.ID, 8)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := storetest.SubmitReceipt(ctx, s, p.ID, 8, "f", "u", "photo"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ExpireDiscountOrders(ctx, time.Hour); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	mustExec(t, s.Pool(), `update orders set created_at = now() - interval '3 hours'`)
	if n, err := s.ExpireDiscountOrders(ctx, time.Hour); err != nil || n != 1 || used(t, s) != 1 {
		t.Fatal(n, err, used(t, s))
	}
	if o, _ := s.Order(ctx, idle.ID); o.Status != store.OrderCancelled {
		t.Fatal(o.Status)
	}
	// a rejected receipt gives the use back
	if _, _, err := storetest.Reject(ctx, s, p.ID, 1); err != nil || used(t, s) != 0 {
		t.Fatal(err, used(t, s))
	}
}

func TestOneInstanceNeverSeesOrSpendsAnothersCodes(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	a, b := open(t, db, "inst_A"), open(t, db, "inst_B")
	d := code(t, a, store.Discount{Code: "MINE", Percent: 10})
	o := openBuy(t, b, 7, "a", 1000)
	if _, err := b.DiscountOrder(ctx, o.ID, 7, "MINE", time.Now()); !errors.Is(err, store.ErrCodeUnknown) {
		t.Fatal(err)
	}
	if list, _ := b.Discounts(ctx); len(list) != 0 {
		t.Fatal(list)
	}
	if err := b.DeleteDiscount(ctx, d.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatal(err)
	}
	code(t, b, store.Discount{Code: "MINE", Percent: 50}) // the same word is another shop's own
}

func TestTheInviterIsStoredOnlyForANewCustomerAndNeverOneself(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	const inviter, newcomer = int64(3_000_000_001), int64(3_000_000_002)
	_, _, _ = s.EnsureUser(ctx, inviter, "boss")
	_, _, _ = s.EnsureUser(ctx, 7, "old")
	for _, c := range []struct{ user, by int64 }{
		{7, inviter},        // already a customer
		{inviter, inviter},  // oneself
		{50, 50},            // oneself, brand new
		{51, 999},           // nobody
		{newcomer, inviter}, // the only one that counts
		{newcomer, 7},       // never changed
	} {
		if _, _, err := s.EnsureInvitedUser(ctx, c.user, "", c.by); err != nil {
			t.Fatal(c, err)
		}
	}
	for _, f := range []store.ReferralFilter{{}, {User: inviter}, {Before: inviter + 1}} {
		list, err := s.Referrals(ctx, f)
		if err != nil || len(list) != 1 || list[0].Inviter != inviter || list[0].Invited != 1 || list[0].Name != "boss" {
			t.Fatal(f, list, err)
		}
	}
	if list, err := s.Referrals(ctx, store.ReferralFilter{User: inviter + 5}); err != nil || list == nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

// refunded closes an invited customer's paid order, then takes it back the way
// a refund does.
func TestARefundTakesTheRewardBackOnceAndNeverBelowZero(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	const inviter, invitee = int64(3_000_000_001), int64(3_000_000_002)
	_, _, _ = s.EnsureUser(ctx, inviter, "")
	_, _, _ = s.EnsureInvitedUser(ctx, invitee, "", inviter)
	if err := s.SetSettings(ctx, map[string]string{settings.KeyReferralOn: "1", settings.KeyReferralPercent: "25"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.AdjustWallet(ctx, invitee, "IRT", 2000, 1, "seed"); err != nil {
		t.Fatal(err)
	}
	o := openBuy(t, s, invitee, "a", 999)
	if _, _, err := storetest.PayWithWallet(ctx, s, o.ID, invitee); err != nil {
		t.Fatal(err)
	}
	balance := func() int64 {
		b, err := s.WalletBalance(ctx, inviter, "IRT")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	p, err := s.CreatePanel(ctx, input("de-1"))
	if err != nil {
		t.Fatal(err)
	}
	v, _, err := s.CreateService(ctx, store.NewService{UserID: invitee, ProductTitle: "x", Currency: "IRT", PanelID: p.ID,
		Username: "vpn_ref001", Status: store.SvcActive, OrderID: o.ID})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 { // closing it again pays nothing more
		if err := s.MarkFulfilled(ctx, o.ID, v.ID); err != nil {
			t.Fatal(err)
		}
	}
	if balance() != 249 {
		t.Fatal(balance())
	}
	// the inviter spent part of it
	if _, _, err := s.AdjustWallet(ctx, inviter, "IRT", -200, 1, "spent"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, s.Pool(), `update orders set status = 'paid'`)
	for range 2 {
		if _, _, err := s.RefundOrder(ctx, o.ID, "test"); err != nil {
			t.Fatal(err)
		}
	}
	bal, sum, err := s.WalletTotals(ctx, inviter, "IRT")
	if err != nil || bal != 0 || sum != 0 {
		t.Fatal(bal, sum, err)
	}
	_, reversed, err := s.ReferralTotals(ctx)
	if err != nil || reversed["IRT"] != 49 {
		t.Fatal(reversed, err)
	}
}
