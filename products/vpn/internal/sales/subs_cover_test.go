package sales_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// feed is what the customer of a service is given, joined.
func (r *subRig) feed(id int64) string {
	r.t.Helper()
	lines, _, _ := r.d.SubFeed(context.Background(), r.service(id))
	return strings.Join(lines, "\n")
}

// later runs two job rounds past the wait after a failure.
func (r *subRig) later() {
	r.now = r.now.Add(time.Hour)
	r.sync()
	r.sync()
}

func (r *subRig) status(panelAt int) panel.Status { return r.mustOn(panelAt).Status }

// A service on panel A is given a sub that holds only B, and B is down.
func TestNobodyIsCutOffWhileTheNewPanelIsNotThere(t *testing.T) {
	r := newSubRig(t, 2)
	id := r.sub(0, []int{r.prod.ID}, r.line(0))
	v := r.sold("a")
	r.use(0, 2)
	r.sync()

	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	r.sub(id, []int{r.prod.ID}, r.line(1))
	r.sync()
	r.later()
	if r.status(0) != panel.StatusActive || !strings.Contains(r.feed(v.ID), "p0.") {
		t.Fatalf("cut off: %s, feed %q", r.status(0), r.feed(v.ID))
	}
	r.use(0, 1)
	r.sync()
	r.used(v.ID, 3)

	r.panels[r.pids[1]].Fail(nil)
	r.later()
	if r.status(1) != panel.StatusActive || r.status(0) != panel.StatusDisabled {
		t.Fatalf("after B came back: A %s, B %s", r.status(0), r.status(1))
	}
	if got := r.feed(v.ID); !strings.Contains(got, "p1.") || strings.Contains(got, "p0.") {
		t.Fatalf("feed %q", got)
	}
	r.use(1, 4)
	r.sync()
	r.used(v.ID, 7)
}

// A sub edit replaces every panel of a service while the new one cannot create.
func TestTheLastWorkingAccountsStayUntilAReplacementIsMade(t *testing.T) {
	r := newSubRig(t, 3)
	id := r.sub(0, []int{r.prod.ID}, r.line(0), r.line(1))
	v := r.sold("a")
	r.panels[r.pids[2]].Fail(panel.ErrRejected)
	r.sub(id, []int{r.prod.ID}, r.line(2))
	r.sync()
	r.later()
	got := r.feed(v.ID)
	if r.status(0) != panel.StatusActive || r.status(1) != panel.StatusActive || !strings.Contains(got, "p0.") || !strings.Contains(got, "p1.") {
		t.Fatalf("cut off: %s %s, feed %q", r.status(0), r.status(1), got)
	}
	r.panels[r.pids[2]].Fail(nil)
	r.later()
	if r.status(0) != panel.StatusDisabled || r.status(1) != panel.StatusDisabled || r.status(2) != panel.StatusActive {
		t.Fatalf("%s %s %s", r.status(0), r.status(1), r.status(2))
	}
}

// A panel listing taken before a change must not undo the change.
func TestAnOldListingDoesNotUndoARenewalOrANewLink(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	r.sub(0, []int{r.prod.ID}, r.line(0), r.line(1))
	v := r.sold("a")
	r.sync()
	drv := r.panels[r.pids[1]]
	listed, err := drv.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	users := map[string]panel.User{}
	for _, u := range listed {
		users[u.Username] = u
	}
	listedAt := r.now

	r.now = r.now.Add(time.Minute)
	r.fund(7, 1000)
	if err := renew(t, r, v.ID, "r"); err != nil {
		t.Fatal(err)
	}
	if err := r.st.MarkRevoke(ctx, v.ID, 0, true); err != nil {
		t.Fatal(err)
	}
	if err := r.k.Apply(ctx, v.ID, true); err != nil {
		t.Fatal(err)
	}
	before, _ := r.st.Accounts(ctx, v.ID)
	updates := drv.Calls("UpdateUser") + drv.Calls("EnableUser")

	r.k.Observe(ctx, r.pids[1], users, listedAt)

	after, _ := r.st.Accounts(ctx, v.ID)
	for i := range after {
		a, b := after[i].Applied, before[i].Applied
		if a.Expire != b.Expire || a.Limit < 0 || after[i].SubURL != before[i].SubURL || !after[i].Made {
			t.Fatalf("undone: %+v then %+v", before[i], after[i])
		}
	}
	if got := drv.Calls("UpdateUser") + drv.Calls("EnableUser"); got != updates {
		t.Fatalf("the panel was told again because of an old listing (%d, was %d)", got, updates)
	}
}

// With the switch off, a new sale, renewal and the jobs work as without subs.
func TestSwitchedOffEveryPathBehavesAsBefore(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	r.sub(0, []int{r.prod.ID}, r.line(0), r.line(1))
	if err := r.st.SetSetting(ctx, "feature.subs", "0"); err != nil {
		t.Fatal(err)
	}
	v := r.sold("a")
	single := func(step string) {
		t.Helper()
		if list, _ := r.st.Accounts(ctx, v.ID); len(list) != 0 || r.accounts() != 1 {
			t.Fatalf("%s: %d rows, %d accounts", step, len(list), r.accounts())
		}
	}
	single("purchase")
	r.fund(7, 100000)
	if err := r.st.SetSetting(ctx, "extra_gb_price", "100"); err != nil {
		t.Fatal(err)
	}
	if err := renew(t, r, v.ID, "r"); err != nil {
		t.Fatal(err)
	}
	o, err := r.s.StartExtraVolume(ctx, 7, v.ID, 5, "v")
	if err == nil {
		_, err = r.s.PayWithWallet(ctx, o.ID, 7)
	}
	if err != nil {
		t.Fatal(err)
	}
	single("renewal and volume")
	at := 0
	if _, ok := r.on(0); !ok {
		at = 1
	}
	r.use(at, 3)
	r.sync()
	r.used(v.ID, 3)
	single("sync")
	if _, ok, _ := r.d.SubFeed(ctx, r.service(v.ID)); ok || r.s.Shared(ctx, v.ID) {
		t.Fatal("delivery still composes a sub")
	}
	r.now = r.service(v.ID).ExpiresAt.Add(time.Hour)
	for _, id := range r.pids {
		r.setHealth(id, true)
	}
	r.j.Expire(ctx)
	if r.status(at) != panel.StatusDisabled {
		t.Fatalf("expired account is %s", r.status(at))
	}
	single("expiry")
}

func TestSwitchingOffLeavesSharedServicesWorking(t *testing.T) {
	r, v := twoPanels(t)
	ctx := context.Background()
	r.use(0, 2)
	r.use(1, 3)
	r.sync()
	feed := r.feed(v.ID)
	if err := r.st.SetSetting(ctx, "feature.subs", "0"); err != nil {
		t.Fatal(err)
	}
	r.later()
	r.used(v.ID, 5)
	for i := range r.pids {
		if r.status(i) != panel.StatusActive {
			t.Fatalf("panel %d is %s", i, r.status(i))
		}
	}
	if got := r.feed(v.ID); got != feed {
		t.Fatalf("feed changed: %q", got)
	}
	r.fund(7, 1000)
	if err := renew(t, r, v.ID, "r"); err != nil {
		t.Fatal(err)
	}
	r.used(v.ID, 0)
	for i := range r.pids {
		if u := r.mustOn(i); u.ExpiresAt.Unix() != r.service(v.ID).ExpiresAt.Unix() {
			t.Fatalf("panel %d not renewed", i)
		}
	}
	// a new sale is a plain one
	r.fund(8, 1000)
	out, err := r.buy(8, "b")
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := r.st.Accounts(ctx, out.Service.ID); len(list) != 0 {
		t.Fatalf("a new sale is shared: %v", list)
	}
}
