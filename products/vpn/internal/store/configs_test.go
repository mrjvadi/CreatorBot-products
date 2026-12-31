package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

// marzbanWith adds a healthy panel with these protocols and returns its id.
func marzbanWith(t *testing.T, s *store.Store, name string, protocols ...string) int {
	t.Helper()
	in := input(name)
	in.Inbounds = protocols
	p, err := s.CreatePanel(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetHealth(t.Context(), p.ID, store.HealthResult{Healthy: true, At: time.Now(), NextAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func location(t *testing.T, s *store.Store, label string, panels ...int) int {
	t.Helper()
	l, err := s.CreateLocation(t.Context(), store.LocationInput{Label: label, Visible: true, PanelIDs: panels})
	if err != nil {
		t.Fatal(err)
	}
	return l.ID
}

// oldSale is what a bot of an older version sells at a location: the panels
// listing it and the inbounds written on them.
func oldSale(t *testing.T, s *store.Store, loc int) map[int][]string {
	t.Helper()
	panels, err := s.SellablePanels(t.Context(), loc)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int][]string{}
	for _, p := range panels {
		out[p.ID] = p.Inbounds
	}
	return out
}

func offered(t *testing.T, s *store.Store, loc int) map[int][]string {
	t.Helper()
	offers, err := s.Offers(t.Context(), loc)
	if err != nil {
		t.Fatal(err)
	}
	out := map[int][]string{}
	for _, o := range offers {
		for _, c := range o.Configs {
			out[o.Panel.ID] = append(out[o.Panel.ID], c.Ref)
		}
	}
	return out
}

func configID(ctx context.Context, t *testing.T, s *store.Store, panelID int, ref string) int {
	t.Helper()
	all, err := s.Configs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range all {
		if c.PanelID == panelID && c.Ref == ref {
			return c.ID
		}
	}
	t.Fatalf("no config %d/%s in %+v", panelID, ref, all)
	return 0
}

func same(t *testing.T, what string, got, want map[int][]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %v, want %v", what, got, want)
	}
	for id, refs := range want {
		if !slices.Equal(got[id], refs) {
			t.Fatalf("%s: got %v, want %v", what, got, want)
		}
	}
}

// Data written before the upgrade sells the same afterwards, on both paths.
func TestAShopFromBeforeTheUpgradeSellsAsBefore(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a, b := marzbanWith(t, s, "a", "vless", "trojan"), marzbanWith(t, s, "b", "vmess")
	de, fr := location(t, s, "de", a, b), location(t, s, "fr", b)
	// as the old version left it: the old columns, and no config at all
	for _, q := range []string{`delete from configs`, `update panels set configs_adopted = false`} {
		if _, err := s.Pool().Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	same(t, "before", oldSale(t, s, de), map[int][]string{a: {"vless", "trojan"}, b: {"vmess"}})
	for range 2 { // every start of the bot calls it
		if err := s.AdoptConfigs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	same(t, "de", offered(t, s, de), map[int][]string{a: {"vless", "trojan"}, b: {"vmess"}})
	same(t, "fr", offered(t, s, fr), map[int][]string{b: {"vmess"}})
	same(t, "old bot", oldSale(t, s, de), map[int][]string{a: {"vless", "trojan"}, b: {"vmess"}})
}

// An old bot running beside this one never sells an inbound the new page did
// not give to that location.
func TestAnOldBotSellsFromTheRightPanelAndInbound(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	a, b := marzbanWith(t, s, "a", "vless", "trojan"), marzbanWith(t, s, "b", "vless")
	de, fr := location(t, s, "de"), location(t, s, "fr")
	patch := func(panelID int, ref string, p store.ConfigPatch) {
		t.Helper()
		if err := s.UpdateConfigs(ctx, []int{configID(ctx, t, s, panelID, ref)}, p); err != nil {
			t.Fatal(err)
		}
	}
	patch(a, "vless", store.ConfigPatch{SetLocations: []int{de}})
	patch(a, "trojan", store.ConfigPatch{SetLocations: []int{fr}})
	patch(b, "vless", store.ConfigPatch{SetLocations: []int{fr}})
	// one column per panel: an inbound of another location is never named
	for loc, sold := range map[int]map[int][]string{de: offered(t, s, de), fr: offered(t, s, fr)} {
		for id, refs := range oldSale(t, s, loc) {
			for _, ref := range refs {
				if !slices.Contains(sold[id], ref) {
					t.Fatalf("an old bot sells %d/%s at %d, which sells %v", id, ref, loc, sold)
				}
			}
		}
	}
	same(t, "de", oldSale(t, s, de), map[int][]string{a: {"vless"}})

	off := false
	patch(a, "vless", store.ConfigPatch{Enabled: &off})
	same(t, "de with vless off", oldSale(t, s, de), map[int][]string{})

	cat, err := s.CreateCategory(ctx, store.CategoryInput{Title: "vip", Visible: true})
	if err != nil {
		t.Fatal(err)
	}
	patch(b, "vless", store.ConfigPatch{SetCategories: []int{cat.ID}})
	if _, ok := oldSale(t, s, fr)[b]; ok {
		t.Fatal("an old bot knows no categories: a restricted inbound is not for it")
	}
}

func TestHostsAreCountedOrderedAndOnlyThenServed(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p := marzbanWith(t, s, "a", "vless")
	cfg := configID(ctx, t, s, p, "vless")
	add := func(name string, on bool) int64 {
		t.Helper()
		h := store.ConfigHost{ConfigID: cfg, Host: hostline.Host{Remark: name, Address: []string{"h.example.com"}, Enabled: on}}
		id, err := s.SaveConfigHost(ctx, h)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	one, two := add("one", true), add("two", false)
	if err := s.OrderConfigHosts(ctx, cfg, "", []int64{one}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("an order naming some hosts: %v", err)
	}
	if err := s.OrderConfigHosts(ctx, cfg, "", []int64{two, one}); err != nil {
		t.Fatal(err)
	}
	list, err := s.ConfigHosts(ctx, cfg)
	if err != nil || len(list) != 2 || list[0].ID != two || list[0].Enabled || list[0].Address[0] != "h.example.com" {
		t.Fatalf("%+v %v", list, err)
	}
	counts, err := s.HostCounts(ctx)
	if err != nil || counts[store.HostKey{ConfigID: cfg}] != 2 {
		t.Fatalf("%v %v", counts, err)
	}
	if err := s.DeleteConfigHost(ctx, cfg, two); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteConfigHost(ctx, cfg, two); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("deleted twice: %v", err)
	}
}

// What the panel no longer lists is quarantined at the first complete sync
// and deleted at the second; an empty or incomplete answer marks and
// deletes nothing (LAW-BOT-VPN-10).
func TestASyncNeverSwitchesTheShopOffByAccident(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	p := marzbanWith(t, s, "a", "vless")
	de := location(t, s, "de", p)
	sync := func(refs ...string) {
		t.Helper()
		inv := panel.Inventory{}
		for _, r := range refs {
			inv.Configs = append(inv.Configs, panel.ConfigInfo{Ref: r, Title: r, Protocol: r})
		}
		if err := s.SyncConfigs(ctx, p, inv, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	same(t, "empty answer", offered(t, s, de), map[int][]string{p: {"vless"}})
	sync("vless", "trojan")
	same(t, "a new one arrives off", offered(t, s, de), map[int][]string{p: {"vless"}})
	sync("trojan")
	same(t, "vanished", offered(t, s, de), map[int][]string{})
	if oldSale(t, s, de)[p] != nil {
		t.Fatal("an old bot still sells what is gone")
	}
	refs := func() map[string]bool {
		out := map[string]bool{}
		list, err := s.Configs(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range list {
			out[c.Ref] = c.Missing()
		}
		return out
	}
	if got := refs(); !got["vless"] {
		t.Fatalf("first absence must quarantine, not delete: %v", got)
	}
	sync()
	if got := refs(); !got["vless"] {
		t.Fatalf("an empty answer deleted or unmarked: %v", got)
	}
	sync("trojan", "")
	if got := refs(); !got["vless"] {
		t.Fatalf("an incomplete answer deleted: %v", got)
	}
	sync("trojan")
	if got := refs(); len(got) != 1 {
		t.Fatalf("second complete absence must delete: %v", got)
	} else if _, there := got["vless"]; there {
		t.Fatalf("gone config still there: %v", got)
	}
}
