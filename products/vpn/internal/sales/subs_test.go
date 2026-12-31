package sales_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestAProductWithASubIsMadeOnEveryPanelOfTheSub(t *testing.T) {
	r := newSubRig(t, 3)
	r.sub(0, []int{r.prod.ID}, r.line(2), r.line(1))
	v := r.sold("a")
	if _, ok := r.on(0); ok {
		t.Fatal("an account on a panel outside the sub")
	}
	r.mustOn(1)
	r.mustOn(2)
	if v.PanelID != r.pids[2] {
		t.Fatalf("own panel %d, want the sub's first %d", v.PanelID, r.pids[2])
	}
	got, ok, _ := r.d.SubFeed(context.Background(), r.service(v.ID))
	if !ok || len(got) != 2 || !strings.Contains(got[0], "p2.") || !strings.Contains(got[1], "p1.") {
		t.Fatalf("feed in the sub's order: %v %v", ok, got)
	}
}

func TestEditingASubKeepsTheTokenAndChangesTheList(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	id := r.sub(0, []int{r.prod.ID}, r.line(0))
	v := r.sold("a")
	token, err := r.st.SubToken(ctx, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	r.sub(id, []int{r.prod.ID}, r.line(1), r.line(0))
	r.sync()
	after, err := r.st.SubToken(ctx, v.ID)
	if err != nil || after != token {
		t.Fatalf("token changed: %v", err)
	}
	got, _, _ := r.d.SubFeed(ctx, r.service(v.ID))
	if len(got) != 2 || !strings.Contains(got[0], "p1.") {
		t.Fatalf("new order not served: %v", got)
	}
	// a line taken out switches its account off, it is not deleted
	r.sub(id, []int{r.prod.ID}, r.line(1))
	r.sync()
	if u := r.mustOn(0); u.Status != panel.StatusDisabled {
		t.Fatalf("dropped panel still %s", u.Status)
	}
	if got, _, _ = r.d.SubFeed(ctx, r.service(v.ID)); len(got) != 1 {
		t.Fatalf("dropped line still served: %v", got)
	}
}

func TestTheServicesOwnSubBeatsItsProducts(t *testing.T) {
	r := newSubRig(t, 3)
	ctx := context.Background()
	r.sub(0, []int{r.prod.ID}, r.line(0))
	v := r.sold("a")
	own := r.sub(0, nil, r.line(1), r.line(2))
	if err := r.st.SetServiceSub(ctx, v.ID, &own); err != nil {
		t.Fatal(err)
	}
	r.sync()
	if got, _, _ := r.d.SubFeed(ctx, r.service(v.ID)); len(got) != 2 {
		t.Fatalf("own sub: %v", got)
	}
	// an own sub with nothing usable falls back to the product's
	r.sub(own, nil)
	r.sync()
	if got, _, _ := r.d.SubFeed(ctx, r.service(v.ID)); len(got) != 1 || !strings.Contains(got[0], "p0.") {
		t.Fatalf("fallback to the product's sub: %v", got)
	}
}

func TestSwitchedOffOrUnusableASubIsNotThere(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	host, err := r.st.SaveConfigHost(ctx, store.ConfigHost{ConfigID: r.line(1).ConfigID, Inbound: r.line(1).Inbound, Host: hostOf("cdn")})
	if err != nil {
		t.Fatal(err)
	}
	item := r.line(1)
	item.HostID = &host
	r.sub(0, []int{r.prod.ID}, item)
	if plan, err := r.st.ProductSub(ctx, r.prod.ID); err != nil || len(plan) != 1 {
		t.Fatalf("plan %v %v", plan, err)
	}
	off := hostOf("cdn")
	off.ID, off.Enabled = host, false
	if _, err := r.st.SaveConfigHost(ctx, store.ConfigHost{ConfigID: item.ConfigID, Inbound: item.Inbound, Host: off}); err != nil {
		t.Fatal(err)
	}
	if plan, _ := r.st.ProductSub(ctx, r.prod.ID); len(plan) != 0 {
		t.Fatal("a host switched off still counts")
	}
	if err := r.st.DeleteConfigHost(ctx, item.ConfigID, host); err != nil {
		t.Fatal(err)
	}
	subs, _ := r.st.Subs(ctx)
	if len(subs) != 1 || len(subs[0].Items) != 0 {
		t.Fatalf("a deleted host did not leave the sub: %v", subs)
	}
	r.sub(subs[0].ID, []int{r.prod.ID}, r.line(1))
	if err := r.st.SetSetting(ctx, "feature.subs", "0"); err != nil {
		t.Fatal(err)
	}
	v := r.sold("a")
	if _, ok, _ := r.d.SubFeed(ctx, v); ok {
		t.Fatal("switched off, yet composed")
	}
	if list, _ := r.st.Accounts(ctx, v.ID); len(list) != 0 || r.accounts() != 1 {
		t.Fatalf("switched off, yet shared: %d rows %d accounts", len(list), r.accounts())
	}
}

func TestASubInUseCannotBeDeletedAndAStockPanelIsRefused(t *testing.T) {
	r := newSubRig(t, 1)
	ctx := context.Background()
	id := r.sub(0, []int{r.prod.ID}, r.line(0))
	if err := r.st.DeleteSub(ctx, id); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("deleted a sub in use: %v", err)
	}
	if err := r.st.DeletePanel(ctx, r.pids[0]); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("deleted a panel a sub uses: %v", err)
	}
	r.sub(id, nil, r.line(0))
	if err := r.st.DeleteSub(ctx, id); err != nil {
		t.Fatal(err)
	}
}

func TestAPanelThatFailsAtPurchaseIsTriedAgainWithoutASecondAccount(t *testing.T) {
	r := newSubRig(t, 2)
	r.sub(0, []int{r.prod.ID}, r.line(0), r.line(1))
	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	v := r.sold("a")
	if r.balance(7) != 0 || len(r.rec.admins) != 1 || !strings.Contains(r.rec.admins[0], "p1") {
		t.Fatalf("balance %d, admins %v", r.balance(7), r.rec.admins)
	}
	r.panels[r.pids[1]].Fail(nil)
	r.sync()
	r.now = r.now.Add(time.Hour) // past the wait after a failure
	r.sync()
	r.sync()
	r.mustOn(1)
	if n := len(r.panels[r.pids[1]].Users()); n != 1 || r.panels[r.pids[1]].Calls("CreateUser") > 3 {
		t.Fatalf("%d accounts, %d creations", n, r.panels[r.pids[1]].Calls("CreateUser"))
	}
	list, _ := r.st.Accounts(context.Background(), v.ID)
	if slices.ContainsFunc(list, func(a store.Account) bool { return !a.Made || a.LastError != "" }) {
		t.Fatalf("accounts not healed: %+v", list)
	}
}

// The reply of an earlier try was lost: the account is there already.
func TestAnAccountFoundOnThePanelIsTakenOver(t *testing.T) {
	r := newSubRig(t, 2)
	ctx := context.Background()
	r.sub(0, []int{r.prod.ID}, r.line(0), r.line(1))
	r.panels[r.pids[1]].Fail(panel.ErrUnavailable)
	v := r.sold("a")
	r.panels[r.pids[1]].Fail(nil)
	list, _ := r.st.Accounts(ctx, v.ID)
	name := list[1].Username
	if _, err := r.panels[r.pids[1]].CreateUser(ctx, panel.CreateRequest{Username: name, DataLimit: 1}); err != nil {
		t.Fatal(err)
	}
	if err := r.k.Apply(ctx, v.ID, true); err != nil {
		t.Fatal(err)
	}
	u := r.mustOn(1)
	if len(r.panels[r.pids[1]].Users()) != 1 || u.DataLimit != 10<<30 {
		t.Fatalf("not adopted: %d accounts, limit %d", len(r.panels[r.pids[1]].Users()), u.DataLimit)
	}
}

func TestNoPanelOfTheSubWorkingRefundsOnce(t *testing.T) {
	r := newSubRig(t, 2)
	r.sub(0, []int{r.prod.ID}, r.line(0), r.line(1))
	for _, id := range r.pids {
		r.panels[id].Fail(panel.ErrUnavailable)
	}
	r.fund(7, 1000)
	_, err := r.buy(7, "a")
	r.s.Recover(context.Background(), 0)
	if r.balance(7) != 1000 || r.accounts() != 0 {
		t.Fatalf("balance %d, accounts %d, err %v", r.balance(7), r.accounts(), err)
	}
}

func hostOf(remark string) hostline.Host {
	return hostline.Host{Remark: remark, Address: []string{remark + ".example.com"}, Enabled: true}
}
