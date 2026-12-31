package platformwiring

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestGroupABRegistryCompleteAndPriceUnset(t *testing.T) {
	entries := GroupABEntries()
	if len(entries) != 10 {
		t.Fatalf("want 10 transferred bots, got %d", len(entries))
	}
	groups := map[string]int{}
	for _, e := range entries {
		groups[e.Group]++
		cat := e.Catalog()
		if err := cat.Validate(); err != nil {
			t.Fatalf("%s catalog: %v", e.Slug, err)
		}
		if cat.PriceSet || cat.Sellable {
			t.Fatalf("%s: PriceSet and Sellable must stay false until P0s close and the owner sets prices", e.Slug)
		}
		if e.Slug == "anonymous-chat" && (!cat.ModuleOnly || len(cat.HostSlugs) == 0) {
			t.Fatalf("anonymous-chat must stay a module inside host bots: %+v", cat)
		}
		create, update, err := SeedPlan([]CatalogEntry{cat}, []CatalogEntry{cat})
		if err != nil || len(create) != 0 || len(update) != 0 {
			t.Fatalf("%s: re-seed not a no-op: %v %v %v", e.Slug, create, update, err)
		}
		if err := ValidateAdminPanel(e.AdminPanelSections()); err != nil {
			t.Fatalf("%s panel: %v", e.Slug, err)
		}
		c, err := StoreContractFor(e.Slug)
		if err != nil || c.Setting != "app.instance_id" || c.ContractTable != "app_instance_state" {
			t.Fatalf("%s store contract: %+v %v", e.Slug, c, err)
		}
	}
	if groups["A"] != 5 || groups["B"] != 4 || groups["PVME"] != 1 {
		t.Fatalf("groups: %v", groups)
	}
	if _, err := GroupABEntryFor("guardian"); err == nil {
		t.Fatal("non group A/B slug accepted")
	}
	if err := ValidateAdminPanel([]string{"dashboard"}); err == nil {
		t.Fatal("thin admin panel accepted")
	}
}

func TestGroupABStartFailClosedFree(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	rt, err := StartGroupAB("music-bot", "inst-test-1", t.TempDir(), log)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	if rt.Product != "music-bot" || rt.Instance != "inst-test-1" {
		t.Fatalf("runtime identity: %+v", rt)
	}
	// No signed entitlement proof: plan is free, mandatory join applies,
	// paid gate refuses. Static env never proves paid.
	if rt.Plan() != "free" || !rt.MandatoryJoinUsed() || rt.PaidNow(context.Background()) {
		t.Fatalf("entitlement not fail-closed: plan=%s", rt.Plan())
	}
	if _, err := StartGroupAB("music-bot", "", "", log); err == nil {
		t.Fatal("empty instance accepted")
	}
	if _, err := StartGroupAB("nope", "i1", "", log); err == nil {
		t.Fatal("unknown slug accepted")
	}
}

func TestProductionStoreContractFailClosed(t *testing.T) {
	ctx := context.Background()
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	if _, err := OpenProductionStore(ctx, "giveaway", "i1", env(nil)); !errors.Is(err, ErrStoreMode) {
		t.Fatalf("unset mode: %v", err)
	}
	if pool, err := OpenProductionStore(ctx, "giveaway", "i1", env(map[string]string{EnvStoreMode: "fake"})); pool != nil || err != nil {
		t.Fatalf("fake mode: %v %v", pool, err)
	}
	if _, err := OpenProductionStore(ctx, "giveaway", "i1", env(map[string]string{EnvStoreMode: "production"})); !errors.Is(err, ErrNoDatabase) {
		t.Fatalf("production without DSN: %v", err)
	}
	if _, err := OpenProductionStore(ctx, "giveaway", "", env(map[string]string{EnvStoreMode: "production", EnvDatabaseURL: "postgres://x"})); !errors.Is(err, ErrNoInstance) {
		t.Fatalf("production without instance: %v", err)
	}
	sql := ContractMigrationSQL()
	for _, want := range []string{"FORCE ROW LEVEL SECURITY", "WITH CHECK", "app.instance_id', true", "PRIMARY KEY (instance_id, id)"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("contract SQL missing %q", want)
		}
	}
}
