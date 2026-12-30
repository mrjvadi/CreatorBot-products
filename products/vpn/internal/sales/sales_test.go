package sales_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/store/storetest"
)

// V1: a panel that failed its last check is not offered and not sold from.
func TestAnUnhealthyPanelIsNeverSoldFrom(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	if ls, err := r.s.Locations(ctx); err != nil || len(ls) != 1 {
		t.Fatal(ls, err)
	}
	r.setHealth(r.pids[0], false)
	if ls, _ := r.s.Locations(ctx); len(ls) != 0 {
		t.Fatalf("an unhealthy panel's location is offered: %+v", ls)
	}
	if ps, _ := r.s.ProductsAt(ctx, r.loc.ID); len(ps) != 0 {
		t.Fatal("products of a dead location are offered")
	}
	if _, err := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "k"); !errors.Is(err, sales.ErrNoStock) {
		t.Fatalf("an order was opened on a dead panel: %v", err)
	}
}

func TestBuyingFromTheWalletCreatesTheAccountWithTheNamingPatternAndDeliversOnce(t *testing.T) {
	r := newRig(t, 1)
	r.fund(7, 1500)
	out, err := r.buy(7, "k1")
	if err != nil {
		t.Fatal(err)
	}
	if out.Service.Username != "vpn_000001" || out.Service.Status != store.SvcActive || out.SubURL == "" {
		t.Fatalf("%+v", out)
	}
	acct := r.panels[r.pids[0]].Users()["vpn_000001"]
	if acct.DataLimit != 10<<30 || !acct.ExpiresAt.Equal(r.now.AddDate(0, 0, 30)) {
		t.Fatalf("account = %+v", acct)
	}
	if r.balance(7) != 500 || r.rec.count() != 1 {
		t.Fatalf("balance=%d delivered=%d", r.balance(7), r.rec.count())
	}
	if out.Service.OrderID != out.Order.ID || out.Order.Status != store.OrderFulfilled {
		t.Fatalf("order=%+v svc=%+v", out.Order, out.Service)
	}
}

// V2: the same request twice, a retry of the work, a crash that left the
// account on the panel, and many racing completions: one account, one service.
func TestOnePaymentMakesAtMostOneAccount(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 5000)
	o1, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "same")
	o2, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "same")
	if o1.ID != o2.ID {
		t.Fatal("the same request opened two orders")
	}
	if _, err := r.s.PayWithWallet(ctx, o1.ID, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.PayWithWallet(ctx, o1.ID, 7); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("paying twice: %v", err)
	}
	if r.balance(7) != 4000 {
		t.Fatalf("charged %d", 5000-r.balance(7))
	}
	// asking for the work again changes nothing
	again, err := r.s.Complete(ctx, o1.ID)
	if err != nil || again.Changed || r.accounts() != 1 || r.rec.count() != 1 {
		t.Fatalf("again: %+v err=%v accounts=%d delivered=%d", again, err, r.accounts(), r.rec.count())
	}

	// a crash after the account was made but before the service was written:
	// the next try adopts the account instead of making a second
	o3, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "crash")
	if _, _, err := storetest.PayWithWallet(ctx, r.st, o3.ID, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.UpdateOrderDetail(ctx, o3.ID, func(d *store.OrderDetail) { d.Username, d.PanelID = "vpn_crash01", r.pids[0] }); err != nil {
		t.Fatal(err)
	}
	if _, err := r.panels[r.pids[0]].CreateUser(ctx, panel.CreateRequest{Username: "vpn_crash01"}); err != nil {
		t.Fatal(err)
	}
	before := r.accounts()
	out, err := r.s.Complete(ctx, o3.ID)
	if err != nil || out.Service.Username != "vpn_crash01" || r.accounts() != before {
		t.Fatalf("adopt: %+v err=%v accounts %d→%d", out, err, before, r.accounts())
	}

	// racing completions of one paid order
	o4, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "race")
	if _, _, err := storetest.PayWithWallet(ctx, r.st, o4.ID, 7); err != nil {
		t.Fatal(err)
	}
	before = r.accounts()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = r.s.Complete(ctx, o4.ID) }()
	}
	wg.Wait()
	svcs, _ := r.st.Services(ctx, store.ServiceFilter{User: 7})
	n := 0
	for _, s := range svcs {
		if s.OrderID == o4.ID {
			n++
		}
	}
	if n != 1 || r.accounts() != before+1 {
		t.Fatalf("services for the order=%d accounts %d→%d", n, before, r.accounts())
	}
}

// V3: the panel fails after the money was taken: the whole price returns to
// the wallet, once, and everybody is told.
func TestAPanelFailureAfterPaymentRefundsInFullOnce(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 1000)
	r.panels[r.pids[0]].Fail(panel.ErrUnavailable)
	_, err := r.buy(7, "k")
	if !errors.Is(err, sales.ErrRefunded) {
		t.Fatalf("err = %v", err)
	}
	if r.balance(7) != 1000 || r.accounts() != 0 || r.rec.count() != 0 {
		t.Fatalf("balance=%d accounts=%d delivered=%d", r.balance(7), r.accounts(), r.rec.count())
	}
	if len(r.rec.users[7]) != 1 || len(r.rec.admins) != 1 || !strings.Contains(r.rec.admins[0], "unavailable") {
		t.Fatalf("users=%v admins=%v", r.rec.users[7], r.rec.admins)
	}
	orders, _ := r.st.Orders(ctx, store.OrderFilter{User: 7})
	if len(orders) != 1 || orders[0].Status != store.OrderRefunded || orders[0].Detail.FailReason != "unavailable" {
		t.Fatalf("%+v", orders)
	}
	// asking again does not refund twice
	for range 2 {
		if _, err := r.s.Complete(ctx, orders[0].ID); err == nil {
			t.Fatal("a refunded order completed")
		}
	}
	bal, sum, _ := r.st.WalletTotals(ctx, 7, "IRT")
	if r.balance(7) != 1000 || bal != sum {
		t.Fatalf("balance=%d ledger=%d", bal, sum)
	}
}

func TestWhenOnePanelFailsAnotherOfTheLocationServesTheSale(t *testing.T) {
	r := newRig(t, 2)
	r.fund(7, 1000)
	// the least loaded (first) panel is down; the second sells
	r.panels[r.pids[0]].Fail(panel.ErrUnavailable)
	out, err := r.buy(7, "k")
	if err != nil || out.Service.PanelID != r.pids[1] {
		t.Fatalf("%+v err=%v", out.Service, err)
	}
	if r.balance(7) != 0 || len(r.panels[r.pids[1]].Users()) != 1 {
		t.Fatal("wrong money or accounts")
	}
}

func TestSalesGoToTheLeastLoadedHealthyPanel(t *testing.T) {
	r := newRig(t, 2)
	r.fund(7, 3000)
	var used []int
	for _, k := range []string{"a", "b", "c"} {
		out, err := r.buy(7, k)
		if err != nil {
			t.Fatal(err)
		}
		used = append(used, out.Service.PanelID)
	}
	if used[0] == used[1] || used[2] != used[0] {
		t.Fatalf("panels used: %v", used)
	}
}

// V5: renewing, extra days and extra volume switch an expired, disabled or
// exhausted account on again.
func TestRenewAndExtrasReEnableADeadAccount(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 10000)
	if _, _, err := r.st.AdjustWallet(ctx, 7, "IRT", 0+1, 1, "x"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SetSetting(ctx, "extra_gb_price", "100"); err != nil {
		t.Fatal(err)
	}
	_ = r.st.SetSetting(ctx, "extra_day_price", "10")
	out, err := r.buy(7, "k")
	if err != nil {
		t.Fatal(err)
	}
	svc, drv := out.Service, r.panels[r.pids[0]]
	pay := func(o store.Order, err error) sales.Outcome {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		res, err := r.s.PayWithWallet(ctx, o.ID, 7)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}

	// time passes: the account is expired and the bot's job disabled it
	r.now = r.now.AddDate(0, 0, 40)
	if err := drv.DisableUser(ctx, svc.Username); err != nil {
		t.Fatal(err)
	}
	if err := r.st.ApplyServiceChange(ctx, svc.ID, store.ServiceChange{Status: store.SvcExpired}); err != nil {
		t.Fatal(err)
	}
	drv.Use(svc.Username, 4<<30)
	_ = r.st.ApplyServiceChange(ctx, svc.ID, store.ServiceChange{UsedBytes: usedPtr(4 << 30)})
	o, err := r.s.StartRenew(ctx, 7, svc.ID, "r1")
	res := pay(o, err)
	got := drv.Users()[svc.Username]
	if got.Status != panel.StatusActive || !got.ExpiresAt.Equal(r.now.AddDate(0, 0, 30)) || res.Service.Status != store.SvcActive {
		t.Fatalf("renew: account=%+v service=%+v", got, res.Service)
	}
	// the renewal reset the usage and set the package as the cap, not used+package
	if got.UsedData != 0 || res.Service.UsedBytes != 0 || got.DataLimit != 10<<30 || res.Service.VolumeBytes != 10<<30 {
		t.Fatalf("renew did not reset usage: account=%+v service=%+v", got, res.Service)
	}

	// extra days on an account that ended again
	r.now = r.now.AddDate(0, 0, 45)
	_ = drv.DisableUser(ctx, svc.Username)
	_ = r.st.ApplyServiceChange(ctx, svc.ID, store.ServiceChange{Status: store.SvcExpired})
	o, err = r.s.StartExtraDays(ctx, 7, svc.ID, 7, "d1")
	res = pay(o, err)
	got = drv.Users()[svc.Username]
	if got.Status != panel.StatusActive || !got.ExpiresAt.Equal(r.now.AddDate(0, 0, 7)) || res.Service.Status != store.SvcActive {
		t.Fatalf("extra days: account=%+v service=%+v", got, res.Service)
	}

	// extra volume on an exhausted (limited) account
	drv.Use(svc.Username, 11<<30)
	_ = r.st.ApplyServiceChange(ctx, svc.ID, store.ServiceChange{Status: store.SvcLimited})
	o, err = r.s.StartExtraVolume(ctx, 7, svc.ID, 5, "v1")
	res = pay(o, err)
	got = drv.Users()[svc.Username]
	// the renewal reset the cap to 10 GiB; 5 more makes 15
	if got.DataLimit != 15<<30 || res.Service.VolumeBytes != 15<<30 || res.Service.Status != store.SvcActive {
		t.Fatalf("extra volume: account=%+v service=%+v", got, res.Service)
	}
	// each applied once even when completed again
	for range 2 {
		if again, _ := r.s.Complete(ctx, o.ID); again.Changed {
			t.Fatal("an extra was applied twice")
		}
	}
	if drv.Users()[svc.Username].DataLimit != 15<<30 {
		t.Fatal("the cap moved on a repeat")
	}
}

func TestExtrasAreRefusedWhereTheyMakeNoSense(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 5000)
	out, _ := r.buy(7, "k")
	if _, err := r.s.StartExtraVolume(ctx, 7, out.Service.ID, 5, "x"); !errors.Is(err, sales.ErrNotSold) {
		t.Fatalf("extras not priced: %v", err)
	}
	_ = r.st.SetSetting(ctx, "extra_gb_price", "100")
	if _, err := r.s.StartExtraVolume(ctx, 8, out.Service.ID, 5, "x"); !errors.Is(err, sales.ErrNotYours) {
		t.Fatalf("someone else's service: %v", err)
	}
	r.now = r.now.AddDate(0, 0, 60)
	if _, err := r.s.StartExtraVolume(ctx, 7, out.Service.ID, 5, "x2"); !errors.Is(err, sales.ErrServiceEnded) {
		t.Fatalf("volume for an ended service: %v", err)
	}
}

func TestAPanelFailureOnRenewRefundsAndLeavesTheServiceAsItWas(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 3000)
	out, _ := r.buy(7, "k")
	o, _ := r.s.StartRenew(ctx, 7, out.Service.ID, "r")
	r.panels[r.pids[0]].Fail(panel.ErrUnavailable)
	if _, err := r.s.PayWithWallet(ctx, o.ID, 7); !errors.Is(err, sales.ErrRefunded) {
		t.Fatal(err)
	}
	if r.balance(7) != 2000 {
		t.Fatalf("balance %d", r.balance(7))
	}
	got, _ := r.st.Service(ctx, out.Service.ID)
	if got.VolumeBytes != out.Service.VolumeBytes || !got.ExpiresAt.Equal(*out.Service.ExpiresAt) {
		t.Fatalf("service changed: %+v", got)
	}
}

func TestChangingLocationCreatesOnTheNewPanelThenRemovesTheOld(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 2)
	// the second panel is its own location
	l2, err := r.st.CreateLocation(ctx, store.LocationInput{Label: "هلند", Visible: true, PanelIDs: []int{r.pids[1]}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.UpdateLocation(ctx, r.loc.ID, store.LocationInput{Label: "آلمان", Visible: true, PanelIDs: []int{r.pids[0]}}); err != nil {
		t.Fatal(err)
	}
	_ = r.st.SetSetting(ctx, "move_fee", "50")
	r.fund(7, 2000)
	out, err := r.buy(7, "k")
	if err != nil || out.Service.PanelID != r.pids[0] {
		t.Fatal(out.Service, err)
	}
	r.panels[r.pids[0]].Use(out.Service.Username, 4<<30)

	// the new panel is down: the fee comes back and nothing moved
	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	o, err := r.s.StartMove(ctx, 7, out.Service.ID, l2.ID, "m1")
	if err != nil {
		t.Fatal(err)
	}
	before := r.balance(7)
	if _, err := r.s.PayWithWallet(ctx, o.ID, 7); !errors.Is(err, sales.ErrRefunded) {
		t.Fatal(err)
	}
	if r.balance(7) != before {
		t.Fatalf("fee not returned: %d vs %d", r.balance(7), before)
	}
	if len(r.panels[r.pids[0]].Users()) != 1 {
		t.Fatal("the old account went away although the move failed")
	}

	// the panel heals: the move works, the old account is deleted
	r.panels[r.pids[1]].Fail(nil)
	o, _ = r.s.StartMove(ctx, 7, out.Service.ID, l2.ID, "m2")
	res, err := r.s.PayWithWallet(ctx, o.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	if res.Service.PanelID != r.pids[1] || res.Service.LocationID != l2.ID || res.Service.Username == out.Service.Username {
		t.Fatalf("%+v", res.Service)
	}
	if len(r.panels[r.pids[0]].Users()) != 0 || len(r.panels[r.pids[1]].Users()) != 1 {
		t.Fatalf("old=%d new=%d", len(r.panels[r.pids[0]].Users()), len(r.panels[r.pids[1]].Users()))
	}
	// the customer keeps what is left: 10 GiB - 4 GiB used
	if got := r.panels[r.pids[1]].Users()[res.Service.Username]; got.DataLimit != 6<<30 {
		t.Fatalf("new account limit %d", got.DataLimit)
	}
	if r.balance(7) != before-50 {
		t.Fatalf("fee: balance %d", r.balance(7))
	}
}

func TestACardPaymentIsFulfilledOnApprovalAndEditsTheMessages(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	if _, _, err := r.s.OpenCard(ctx, 0, 7); err == nil {
		t.Fatal("card payment on a missing order")
	}
	o, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "c1")
	if _, _, err := r.s.OpenCard(ctx, o.ID, 7); !errors.Is(err, sales.ErrCardOff) {
		t.Fatalf("no card number: %v", err)
	}
	_ = r.st.SetSetting(ctx, "card_number", "6037 0000 0000 0000")
	p, info, err := r.s.OpenCard(ctx, o.ID, 7)
	if err != nil || info.Number == "" {
		t.Fatal(err)
	}
	if _, err := r.s.SubmitReceipt(ctx, p.ID, 7, "FILE-1", "UNIQ-1", "photo"); err != nil {
		t.Fatal(err)
	}
	if len(r.rec.receipts) != 1 || r.rec.receipts[0].ReceiptFile != "FILE-1" {
		t.Fatalf("admins were not shown the receipt: %+v", r.rec.receipts)
	}
	// the same picture on another order is refused
	o2, _ := r.s.StartBuy(ctx, 8, r.prod.ID, r.loc.ID, "c2")
	p2, _, _ := r.s.OpenCard(ctx, o2.ID, 8)
	if _, err := r.s.SubmitReceipt(ctx, p2.ID, 8, "FILE-2", "UNIQ-1", "photo"); !errors.Is(err, sales.ErrDuplicate) {
		t.Fatalf("duplicate receipt: %v", err)
	}
	if r.rec.count() != 0 || r.accounts() != 0 {
		t.Fatal("served before approval")
	}
	for range 2 { // approving twice serves once
		if _, _, err := r.s.Approve(ctx, p.ID, 1); err != nil {
			t.Fatal(err)
		}
	}
	if r.rec.count() != 1 || r.accounts() != 1 || len(r.rec.decided) != 1 || r.rec.decided[0] != "1:true:1" {
		t.Fatalf("delivered=%d accounts=%d decided=%v", r.rec.count(), r.accounts(), r.rec.decided)
	}
	// rejecting the other: nothing served, the order is cancelled
	if _, changed, err := r.s.Reject(ctx, p2.ID, 1); err != nil || !changed {
		t.Fatal(changed, err)
	}
	got, _ := r.st.Order(ctx, o2.ID)
	if got.Status != store.OrderCancelled || r.accounts() != 1 {
		t.Fatal(got.Status)
	}
	// V9: both decisions are in the audit log with the admin
	log, _ := r.st.AuditLog(ctx, 10)
	seen := map[string]bool{}
	for _, e := range log {
		if e.Actor == 1 {
			seen[e.Action] = true
		}
	}
	if !seen["payment.approve"] || !seen["payment.reject"] {
		t.Fatalf("audit = %+v", log)
	}
}

func TestATopUpByCardChargesTheWalletOnApproval(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	_ = r.st.SetSetting(ctx, "card_number", "6037")
	_ = r.st.SetSetting(ctx, "min_topup", "500")
	if _, err := r.s.StartTopup(ctx, 7, 100, "IRT", "t0"); !errors.Is(err, sales.ErrAmount) {
		t.Fatalf("below the minimum: %v", err)
	}
	o, err := r.s.StartTopup(ctx, 7, 2000, "IRT", "t1")
	if err != nil {
		t.Fatal(err)
	}
	p, _, _ := r.s.OpenCard(ctx, o.ID, 7)
	_, _ = r.s.SubmitReceipt(ctx, p.ID, 7, "F", "U", "photo")
	if _, _, err := r.s.Approve(ctx, p.ID, 1); err != nil {
		t.Fatal(err)
	}
	if r.balance(7) != 2000 || len(r.rec.users[7]) != 1 {
		t.Fatalf("balance=%d said=%v", r.balance(7), r.rec.users[7])
	}
}

func TestStarsPaymentsAreCheckedAndServedOnce(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	o, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "s1")
	if _, err := r.s.OpenStars(ctx, o.ID, 7); !errors.Is(err, sales.ErrStarsOff) {
		t.Fatalf("no rate: %v", err)
	}
	_ = r.st.SetSetting(ctx, "stars_rate", "300") // 1000 / 300 → 4 stars
	p, err := r.s.OpenStars(ctx, o.ID, 7)
	if err != nil || p.Stars != 4 {
		t.Fatal(p.Stars, err)
	}
	payload := "pay:" + itoa(p.ID)
	if !r.s.PreCheckout(ctx, 7, "XTR", 4, payload) {
		t.Fatal("a right payment was refused")
	}
	for _, bad := range []struct {
		from  int64
		cur   string
		total int64
		pl    string
	}{{8, "XTR", 4, payload}, {7, "XTR", 1, payload}, {7, "USD", 4, payload}, {7, "XTR", 4, "pay:999"}, {7, "XTR", 4, "junk"}} {
		if r.s.PreCheckout(ctx, bad.from, bad.cur, bad.total, bad.pl) {
			t.Fatalf("accepted %+v", bad)
		}
	}
	for range 2 { // Telegram redelivers the update
		r.s.StarsPaid(ctx, 7, "XTR", 4, payload, "CHARGE-1")
	}
	if r.rec.count() != 1 || r.accounts() != 1 || len(r.rec.admins) != 0 {
		t.Fatalf("delivered=%d accounts=%d admins=%v", r.rec.count(), r.accounts(), r.rec.admins)
	}
	// a payment that matches nothing is reported, not dropped
	r.s.StarsPaid(ctx, 9, "XTR", 4, "pay:12345", "CHARGE-2")
	if len(r.rec.admins) != 1 || !strings.Contains(r.rec.admins[0], "CHARGE-2") {
		t.Fatalf("admins = %v", r.rec.admins)
	}
}

func TestAPaidOrderLeftByACrashIsCompletedByTheRecoveryJob(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 1000)
	o, _ := r.s.StartBuy(ctx, 7, r.prod.ID, r.loc.ID, "k")
	if _, _, err := storetest.PayWithWallet(ctx, r.st, o.ID, 7); err != nil { // paid, then the process died
		t.Fatal(err)
	}
	if n := r.s.Recover(ctx, time.Hour); n != 0 {
		t.Fatalf("a fresh order was recovered: %d", n)
	}
	if _, err := r.st.Pool().Exec(ctx, `update orders set updated_at = now() - interval '2 hours'`); err != nil {
		t.Fatal(err)
	}
	if n := r.s.Recover(ctx, time.Minute); n != 1 || r.accounts() != 1 || r.rec.count() != 1 {
		t.Fatalf("n=%d accounts=%d delivered=%d", n, r.accounts(), r.rec.count())
	}
	if n := r.s.Recover(ctx, time.Minute); n != 0 {
		t.Fatal("recovered twice")
	}
}

func TestNoBuyerRaceChargesMoreThanTheBalance(t *testing.T) {
	r := newRig(t, 1)
	r.fund(7, 2500) // enough for two
	var ok, poor atomic.Int32
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.buy(7, "k"+itoa(int64(i)))
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, store.ErrInsufficient):
				poor.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 2 || poor.Load() != 4 || r.balance(7) != 500 || r.accounts() != 2 {
		t.Fatalf("ok=%d poor=%d balance=%d accounts=%d", ok.Load(), poor.Load(), r.balance(7), r.accounts())
	}
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}

func usedPtr(n int64) *int64 { return &n }
