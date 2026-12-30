package sales_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

// An existing account is let into the inbound a sub gains on its panel, and a
// panel that refuses keeps its error and is asked again.
func TestASubThatGainsAnInboundOpensItForExistingAccounts(t *testing.T) {
	r := newSubRig(t, 1)
	ctx := context.Background()
	p, err := r.st.CreatePanel(ctx, store.PanelInput{Name: "two", Kind: panel.KindMarzban, Enabled: true,
		Inbounds: []string{"vless", "trojan"}, Secrets: store.Secrets{BaseURL: "https://y.example.com", Username: "a", Password: "b"}})
	if err != nil {
		t.Fatal(err)
	}
	r.pids, r.panels[p.ID] = append(r.pids, p.ID), r.panels[r.pids[0]]
	r.setHealth(p.ID, true)
	var lines []store.SubItem
	configs, _ := r.st.Configs(ctx)
	for _, c := range configs {
		if c.PanelID == p.ID {
			lines = append(lines, store.SubItem{ConfigID: c.ID, Inbound: c.Listeners()[0].Key})
		}
	}
	if len(lines) != 2 {
		t.Fatalf("configs %v", lines)
	}
	fk := r.panels[p.ID]
	id := r.sub(0, []int{r.prod.ID}, lines[0])
	v := r.sold("a")
	name := r.service(v.ID).Username
	before := slices.Clone(fk.Inbounds(name))
	r.sub(id, []int{r.prod.ID}, lines...)

	fk.Fail(panel.ErrUnavailable)
	r.sync()
	list, _ := r.st.Accounts(ctx, v.ID)
	if len(list) != 1 || list[0].LastError == "" {
		t.Fatalf("the failure is not kept: %+v", list)
	}
	fk.Fail(nil)
	r.now = r.now.Add(time.Hour)
	r.sync()
	got := fk.Inbounds(name)
	if len(before) != 1 || len(got) != 2 {
		t.Fatalf("inbounds %v then %v", before, got)
	}
	calls := fk.Calls("SetInbounds")
	r.sync()
	r.sync()
	if fk.Calls("SetInbounds") != calls {
		t.Fatal("the panel is told again with nothing changed")
	}
}
