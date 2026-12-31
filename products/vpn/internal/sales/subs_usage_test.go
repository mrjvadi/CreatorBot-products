package sales_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// twoPanels is a service of 10 GiB shared by two panels.
func twoPanels(t *testing.T) (*subRig, store.Service) {
	t.Helper()
	r := newSubRig(t, 2)
	r.sub(0, []int{r.prod.ID}, r.line(0), r.line(1))
	return r, r.sold("a")
}

func (r *subRig) used(id int64, want int64) {
	r.t.Helper()
	if got := r.service(id).UsedBytes; got != want<<30 {
		r.t.Fatalf("used %d GiB, want %d", got>>30, want)
	}
}

func TestUsageIsTheSumAndSurvivesCounterResetsAndADeadPanel(t *testing.T) {
	r, v := twoPanels(t)
	r.use(0, 3)
	r.use(1, 2)
	r.sync()
	r.used(v.ID, 5)
	r.sync() // nothing new: nothing counted twice
	r.used(v.ID, 5)

	// the panel wipes its own counter and the customer goes on
	if err := r.panels[r.pids[0]].ResetUsage(context.Background(), r.mustOn(0).Username); err != nil {
		t.Fatal(err)
	}
	r.use(0, 1)
	r.sync()
	r.used(v.ID, 6)

	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	r.use(0, 1)
	r.sync()
	r.used(v.ID, 7) // the dead panel's 2 stay
	r.panels[r.pids[1]].Fail(nil)
	r.sync()
	r.used(v.ID, 7)
}

func TestEveryPanelIsGivenWhatIsLeftAndAllAreSwitchedOffAtTheLimit(t *testing.T) {
	r, v := twoPanels(t)
	r.use(0, 6)
	r.sync()
	if got := r.mustOn(1).DataLimit; got > 4<<30+64<<20 {
		t.Fatalf("the other panel may still give %d", got)
	}
	r.use(1, 5)
	r.sync()
	r.used(v.ID, 11)
	if st := r.service(v.ID).Status; st != store.SvcLimited {
		t.Fatalf("status %s", st)
	}
	for i := range r.pids {
		if u := r.mustOn(i); u.Status != panel.StatusDisabled {
			t.Fatalf("panel %d is %s", i, u.Status)
		}
	}

	// more volume opens both again
	ctx := context.Background()
	r.fund(7, 100000)
	if err := r.st.SetSetting(ctx, "extra_gb_price", "100"); err != nil {
		t.Fatal(err)
	}
	o, err := r.s.StartExtraVolume(ctx, 7, v.ID, 5, "v")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.s.PayWithWallet(ctx, o.ID, 7); err != nil {
		t.Fatal(err)
	}
	for i := range r.pids {
		if u := r.mustOn(i); u.Status != panel.StatusActive {
			t.Fatalf("panel %d stayed %s", i, u.Status)
		}
	}
}

func TestTimeRunningOutSwitchesEveryPanelOff(t *testing.T) {
	r, v := twoPanels(t)
	r.now = v.ExpiresAt.Add(time.Hour)
	for _, id := range r.pids {
		r.setHealth(id, true)
	}
	r.j.Expire(context.Background())
	for i := range r.pids {
		if u := r.mustOn(i); u.Status != panel.StatusDisabled {
			t.Fatalf("panel %d is %s", i, u.Status)
		}
	}
}

func renew(t *testing.T, r *subRig, id int64, key string) error {
	t.Helper()
	ctx := context.Background()
	o, err := r.s.StartRenew(ctx, 7, id, key)
	if err != nil {
		return err
	}
	_, err = r.s.PayWithWallet(ctx, o.ID, 7)
	return err
}

func TestRenewalReachesEveryPanelAndStartsANewPeriod(t *testing.T) {
	r, v := twoPanels(t)
	r.use(0, 3)
	r.use(1, 2)
	r.sync()
	r.fund(7, 1000)
	if err := renew(t, r, v.ID, "r"); err != nil {
		t.Fatal(err)
	}
	r.used(v.ID, 0)
	exp := r.service(v.ID).ExpiresAt
	for i := range r.pids {
		u := r.mustOn(i)
		if u.UsedData != 0 || u.ExpiresAt.Unix() != exp.Unix() {
			t.Fatalf("panel %d: used %d, ends %v", i, u.UsedData, u.ExpiresAt)
		}
	}
	r.sync()
	r.used(v.ID, 0)
}

func TestARenewalWithOnePanelDownStillGetsThereLater(t *testing.T) {
	r, v := twoPanels(t)
	r.use(1, 4)
	r.sync()
	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	r.fund(7, 1000)
	if err := renew(t, r, v.ID, "r"); err != nil {
		t.Fatal(err)
	}
	r.used(v.ID, 0)
	r.panels[r.pids[1]].Fail(nil)
	r.now = r.now.Add(time.Hour)
	r.sync()
	r.sync()
	r.used(v.ID, 0)
	if u := r.mustOn(1); u.UsedData != 0 {
		t.Fatalf("counter not reset: %d", u.UsedData)
	}
}

func TestARenewalWithNoPanelAnsweringGivesTheMoneyBack(t *testing.T) {
	r, v := twoPanels(t)
	for _, id := range r.pids {
		r.panels[id].Fail(panel.ErrUnavailable)
	}
	r.fund(7, 1000)
	err := renew(t, r, v.ID, "r")
	r.s.Recover(context.Background(), 0)
	if r.balance(7) != 1000 || !r.service(v.ID).ExpiresAt.Equal(*v.ExpiresAt) {
		t.Fatalf("balance %d, err %v", r.balance(7), err)
	}
}

func TestTwoRenewalsAtOnceAndASubEditKeepOneAccountPerPanel(t *testing.T) {
	r, v := twoPanels(t)
	ctx := context.Background()
	r.fund(7, 2000)
	var orders []int64
	for _, key := range []string{"r1", "r2"} {
		o, err := r.s.StartRenew(ctx, 7, v.ID, key)
		if err != nil {
			t.Fatal(err)
		}
		orders = append(orders, o.ID)
	}
	var wg sync.WaitGroup
	run := func(f func()) {
		wg.Add(1)
		go func() { defer wg.Done(); f() }()
	}
	for _, id := range orders {
		for range 2 { // the same order twice too
			run(func() { _, _ = r.s.PayWithWallet(ctx, id, 7) })
		}
	}
	subs, _ := r.st.Subs(ctx)
	run(func() { r.sub(subs[0].ID, []int{r.prod.ID}, r.line(1), r.line(0)) })
	run(func() { _ = r.k.Apply(ctx, v.ID, true) })
	wg.Wait()
	r.sync()
	if r.balance(7) != 0 {
		t.Fatalf("balance %d: each renewal once", r.balance(7))
	}
	want := v.ExpiresAt.AddDate(0, 0, 60)
	got := r.service(v.ID).ExpiresAt
	if got.Unix() != want.Unix() {
		t.Fatalf("ends %v, want %v", got, want)
	}
	for i := range r.pids {
		if u := r.mustOn(i); len(r.panels[r.pids[i]].Users()) != 1 || u.ExpiresAt.Unix() != want.Unix() {
			t.Fatalf("panel %d: %v", i, u.ExpiresAt)
		}
	}
}

func TestAPanelThatIsDownDoesNotBreakTheLink(t *testing.T) {
	r, v := twoPanels(t)
	ctx := context.Background()
	first, ok, _ := r.d.SubFeed(ctx, r.service(v.ID))
	if !ok || len(first) != 2 {
		t.Fatalf("feed %v", first)
	}
	calls := r.panels[r.pids[1]].Calls("GetUser")
	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	again, ok, _ := r.d.SubFeed(ctx, r.service(v.ID))
	if !ok || len(again) != 2 || r.panels[r.pids[1]].Calls("GetUser") != calls {
		t.Fatalf("stored lines not served: %v", again)
	}
}

func TestTheBotWithoutADomainSendsTheConfigsOfEveryPanel(t *testing.T) {
	r, v := twoPanels(t)
	out := r.d.For(context.Background(), r.service(v.ID), store.Panel{}, nil)
	if len(out.Configs) != 2 {
		t.Fatalf("configs %v", out.Configs)
	}
}
