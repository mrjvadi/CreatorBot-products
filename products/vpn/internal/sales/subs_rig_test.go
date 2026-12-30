package sales_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/delivery"
	"github.com/mrjvadi/products/vpn/internal/jobs"
	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/sales"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// subRig is the rig with the keeper the bot shares between sales, jobs and
// the delivery of configs.
type subRig struct {
	*rig
	k *legs.Keeper
	j *jobs.Jobs
	d *delivery.Resolver
}

func newSubRig(t *testing.T, panels int) *subRig {
	t.Helper()
	r := newRig(t, panels)
	open := func(_ context.Context, p store.Panel) (panel.Panel, error) { return r.panels[p.ID], nil }
	for i, id := range r.pids {
		r.panels[id].Links = []string{"vless://u@p" + string(rune('0'+i)) + ".example.com:443?type=tcp#line"}
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := &delivery.Resolver{Open: open}
	k, err := legs.New(legs.Options{Store: r.st, Open: open, Lines: d.Configs, Now: r.clock, Log: quiet})
	if err != nil {
		t.Fatal(err)
	}
	d.Subs = k
	r.s.UseKeeper(k)
	j := jobs.New(r.st, sales.Opener(open), r.rec, r.clock, quiet)
	j.UseKeeper(k)
	return &subRig{rig: r, k: k, j: j, d: d}
}

// line is the sub line of the panel-th panel's own inbound.
func (r *subRig) line(panelAt int) store.SubItem {
	r.t.Helper()
	all, err := r.st.Configs(context.Background())
	if err != nil {
		r.t.Fatal(err)
	}
	for _, c := range all {
		if c.PanelID == r.pids[panelAt] {
			return store.SubItem{ConfigID: c.ID, Inbound: c.Listeners()[0].Key}
		}
	}
	r.t.Fatal("no config on the panel")
	return store.SubItem{}
}

func (r *subRig) sub(id int64, productIDs []int, items ...store.SubItem) int64 {
	r.t.Helper()
	got, err := r.st.SaveSub(context.Background(), id, store.SubInput{Name: "vip" + string(rune('a'+len(items))), Enabled: true,
		ProductIDs: productIDs, Items: items})
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// on is the account the panel holds, by the only name it has.
func (r *subRig) on(panelAt int) (panel.User, bool) {
	for _, u := range r.panels[r.pids[panelAt]].Users() {
		return u, true
	}
	return panel.User{}, false
}

func (r *subRig) mustOn(panelAt int) panel.User {
	r.t.Helper()
	u, ok := r.on(panelAt)
	if !ok {
		r.t.Fatalf("panel %d holds no account", panelAt)
	}
	return u
}

func (r *subRig) use(panelAt int, gb int64) {
	r.t.Helper()
	r.panels[r.pids[panelAt]].Use(r.mustOn(panelAt).Username, gb<<30)
}

// sync runs a job round a minute later.
func (r *subRig) sync() {
	r.now = r.now.Add(time.Minute)
	for _, id := range r.pids {
		r.setHealth(id, true)
	}
	r.j.Sync(context.Background())
	r.k.Sweep(context.Background())
}

func (r *subRig) service(id int64) store.Service {
	r.t.Helper()
	v, err := r.st.Service(context.Background(), id)
	if err != nil {
		r.t.Fatal(err)
	}
	return v
}

func (r *subRig) sold(key string) store.Service {
	r.t.Helper()
	r.fund(7, 1000)
	out, err := r.buy(7, key)
	if err != nil {
		r.t.Fatal(err)
	}
	return out.Service
}
