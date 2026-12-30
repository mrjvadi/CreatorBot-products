package sales_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/inventory"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/panel/xui"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// severalInbounds puts a 3x-ui with three inbounds in the rig's place of its
// only panel, all of them on and sold at the rig's location.
func severalInbounds(t *testing.T, r *rig) (*paneltest.XUI, panel.Panel) {
	t.Helper()
	ctx := context.Background()
	srv := paneltest.NewXUI("a", "b")
	srv.Modern, srv.Count = true, 3
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	drv, err := xui.New(panel.Config{Kind: panel.KindXUI, BaseURL: ts.URL, Username: "a", Password: "b", SubBaseURL: "https://sub.example/sub"})
	if err != nil {
		t.Fatal(err)
	}
	p, err := r.st.CreatePanel(ctx, store.PanelInput{Name: "x", Kind: panel.KindXUI, Enabled: true,
		Secrets: store.Secrets{BaseURL: ts.URL, Username: "a", Password: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := inventory.Sync(ctx, r.st, p.ID, drv, r.now); err != nil {
		t.Fatal(err)
	}
	all, err := r.st.Configs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var mine, others []int
	for _, c := range all {
		if c.PanelID == p.ID {
			mine = append(mine, c.ID)
		} else {
			others = append(others, c.ID)
		}
	}
	on, off := true, false
	if err := r.st.UpdateConfigs(ctx, mine, store.ConfigPatch{Enabled: &on, SetLocations: []int{r.loc.ID}}); err != nil {
		t.Fatal(err)
	}
	if err := r.st.UpdateConfigs(ctx, others, store.ConfigPatch{Enabled: &off}); err != nil {
		t.Fatal(err)
	}
	r.setHealth(p.ID, true)
	r.s, err = sales.New(sales.Options{Store: r.st, Notifier: r.rec, Now: func() time.Time { return r.now },
		Open: func(context.Context, store.Panel) (panel.Panel, error) { return drv, nil }})
	if err != nil {
		t.Fatal(err)
	}
	return srv, drv
}

func TestAnAccountJoinsEveryInboundOfItsLocation(t *testing.T) {
	r := newRig(t, 1)
	srv, _ := severalInbounds(t, r)
	r.fund(7, 1000)
	out, err := r.buy(7, "k")
	if err != nil || !slices.Equal(srv.Inbounds(out.Service.Username), []int{1, 2, 3}) {
		t.Fatalf("%+v %v", out.Service, err)
	}
	got, err := r.st.ServiceConfigs(context.Background(), out.Service.ID)
	if err != nil || len(got) != 3 || r.balance(7) != 0 {
		t.Fatalf("configs %v, balance %d, %v", got, r.balance(7), err)
	}
}

// Money for an account that could only join some inbounds: all of it goes
// back, and no half account stays on the panel.
func TestAnAccountThatFailsMidwayIsNeitherKeptNorCharged(t *testing.T) {
	r := newRig(t, 1)
	srv, drv := severalInbounds(t, r)
	srv.Partial = true
	r.fund(7, 1000)
	out, err := r.buy(7, "k")
	if !errors.Is(err, sales.ErrRefunded) {
		t.Fatalf("%+v %v", out, err)
	}
	if r.balance(7) != 1000 || r.rec.count() != 0 {
		t.Fatalf("balance=%d delivered=%d", r.balance(7), r.rec.count())
	}
	orders, _ := r.st.Orders(context.Background(), store.OrderFilter{User: 7})
	if len(orders) != 1 || orders[0].Status != store.OrderRefunded {
		t.Fatalf("%+v", orders)
	}
	left, err := drv.ListUsers(context.Background())
	if err != nil || len(left) != 0 {
		t.Fatalf("half-made accounts stayed: %v %v", left, err)
	}
}

// A service sold before the upgrade knows its inbounds afterwards.
func TestAServiceFromBeforeTheUpgradeKeepsItsInbounds(t *testing.T) {
	ctx := context.Background()
	r := newRig(t, 1)
	r.fund(7, 1000)
	out, err := r.buy(7, "k")
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{`delete from configs`, `update panels set configs_adopted = false`} {
		if _, err := r.st.Pool().Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.st.AdoptConfigs(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := r.st.ServiceConfigs(ctx, out.Service.ID)
	if err != nil || len(got) != 1 || got[0].Ref != "vless" {
		t.Fatalf("%+v %v", got, err)
	}
	r.fund(7, 1000)
	if _, err := r.buy(7, "k2"); err != nil {
		t.Fatal(err)
	}
}
