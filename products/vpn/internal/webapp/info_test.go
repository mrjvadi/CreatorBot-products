package webapp_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/legs"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestTheMiniAppShowsDisplayLinesInTheConfigs(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	open := func(_ context.Context, p store.Panel) (panel.Panel, error) { return r.panels[p.ID], nil }
	for _, p := range r.panels {
		p.Links = []string{"vless://u@de.example.com:443?type=tcp#line"}
	}
	k, err := legs.New(legs.Options{Store: r.st, Open: open, Lines: r.links.Configs, Now: r.clock})
	must(t, err)
	r.links.Subs, r.links.Open = k, open
	r.s.UseKeeper(k)
	configs, err := r.st.Configs(ctx)
	must(t, err)
	_, err = r.st.SaveSub(ctx, 0, store.SubInput{Name: "a", Enabled: true, ProductIDs: []int{r.prod.ID}, Items: []store.SubItem{
		{Info: &store.InfoLine{Text: "shown {USERNAME}", Enabled: true}},
		{ConfigID: configs[0].ID, Inbound: configs[0].Listeners()[0].Key},
	}})
	must(t, err)

	r.fund(alice, 5000)
	o := r.order(alice, "info-key-01")
	r.expect(r.as(alice, "POST", fmt.Sprintf("orders/%d/pay", o), map[string]string{"method_id": "wallet"}), 200, "")
	svc := id(t, r.as(alice, "GET", "services", nil).body["services"].([]any)[0])
	got := r.as(alice, "GET", fmt.Sprintf("services/%d/connect", svc), nil)
	r.expect(got, 200, "")
	if !strings.Contains(got.raw, "de.example.com") || !strings.Contains(got.raw, "127.0.0.1") || !strings.Contains(got.raw, "shown") {
		t.Fatalf("connect: %s", got.raw)
	}
}
