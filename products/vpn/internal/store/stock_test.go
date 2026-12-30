package store_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/manual"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
	"github.com/mrjvadi/products/vpn/internal/store"
	"github.com/mrjvadi/products/vpn/internal/testdb"
)

func manualPanel(t *testing.T, s *store.Store, configs ...string) (store.Panel, *store.PanelStock) {
	t.Helper()
	p, err := s.CreatePanel(context.Background(), store.PanelInput{Name: "stock", Kind: panel.KindManual, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) > 0 {
		if _, err := s.ImportStock(context.Background(), p.ID, configs); err != nil {
			t.Fatal(err)
		}
	}
	return p, s.Stock(p.ID)
}

func TestTheManualDriverKeepsToTheContractOnTheRealStock(t *testing.T) {
	s := open(t, testdb.New(t), "inst_A")
	_, stock := manualPanel(t, s, "vless://one", "vless://two")
	p, err := manual.New(stock)
	if err != nil {
		t.Fatal(err)
	}
	paneltest.Lifecycle(t, paneltest.Fixture{Panel: p, NoEnforce: true})
}

func TestEachStockConfigIsSoldOnceUnderConcurrentBuyers(t *testing.T) {
	const configs, buyers = 6, 40
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	var pool []string
	for i := range configs {
		pool = append(pool, fmt.Sprintf("vless://cfg-%d", i))
	}
	_, stock := manualPanel(t, s, pool...)
	var wg sync.WaitGroup
	got := make(chan string, buyers)
	var mu sync.Mutex
	outOfStock := 0
	for i := range buyers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cfg, err := stock.Claim(ctx, fmt.Sprintf("buyer_%02d", i))
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				got <- cfg
			case errors.Is(err, panel.ErrOutOfStock):
				outOfStock++
			default:
				t.Errorf("claim: %v", err)
			}
		}()
	}
	wg.Wait()
	close(got)
	seen := map[string]bool{}
	for cfg := range got {
		if seen[cfg] {
			t.Fatalf("config %q was sold twice", cfg)
		}
		seen[cfg] = true
	}
	if len(seen) != configs || outOfStock != buyers-configs {
		t.Fatalf("sold %d (want %d), out of stock %d (want %d)", len(seen), configs, outOfStock, buyers-configs)
	}
}

func TestAUsernameHoldsOneConfigAndARetiredOneIsNeverHandedOutAgain(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	pn, stock := manualPanel(t, s, "vless://one", "vless://two")
	if _, err := stock.Claim(ctx, "alice_01"); err != nil {
		t.Fatal(err)
	}
	if _, err := stock.Claim(ctx, "alice_01"); !errors.Is(err, panel.ErrExists) {
		t.Fatalf("a second config for the same name: %v", err)
	}
	if err := stock.Release(ctx, "alice_01"); err != nil {
		t.Fatal(err)
	}
	if err := stock.Release(ctx, "alice_01"); !errors.Is(err, panel.ErrNotFound) {
		t.Fatalf("second release: %v", err)
	}
	second, err := stock.Claim(ctx, "bob_02")
	if err != nil || second != "vless://two" {
		t.Fatalf("got %q, %v; the retired config must not come back", second, err)
	}
	if _, err := stock.Claim(ctx, "carol_03"); !errors.Is(err, panel.ErrOutOfStock) {
		t.Fatalf("an empty stock: %v", err)
	}
	if c, _ := s.StockCounts(ctx, pn.ID); c.Free != 0 || c.Held != 1 || c.Retired != 1 {
		t.Fatalf("counts = %+v", c)
	}
	// the retired config cannot be imported again to be sold a second time
	if r, _ := s.ImportStock(ctx, pn.ID, []string{"vless://one"}); r.Duplicates != 1 || r.Added != 0 {
		t.Fatalf("re-import = %+v", r)
	}
}

func TestPastingStockSkipsBlanksAndRepeatsAndRefusesARemotePanel(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	pn, _ := manualPanel(t, s)
	res, err := s.ImportStock(ctx, pn.ID, []string{"vless://a", "  vless://a  ", "", "vless://b"})
	if err != nil || res.Added != 2 || res.Duplicates != 1 || res.Skipped != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	remote, _ := s.CreatePanel(ctx, input("remote"))
	if _, err := s.ImportStock(ctx, remote.ID, []string{"vless://x"}); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("stock on a remote panel: %v", err)
	}
	if _, err := s.ImportStock(ctx, 9999, []string{"vless://x"}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("stock on no panel: %v", err)
	}
	tooMany := make([]string, store.MaxStockImport+1)
	if _, err := s.ImportStock(ctx, pn.ID, tooMany); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("an oversized paste: %v", err)
	}
}

// V7 for stock: the goods are sealed at rest too.
func TestStockConfigsAreSealedAtRest(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t), "inst_A")
	manualPanel(t, s, "vless://uuid-9f1c@host:443?secret=abc")
	var raw []byte
	if err := s.Pool().QueryRow(ctx, `select config_sealed from stock_items`).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("uuid-9f1c")) || bytes.Contains(raw, []byte("vless")) {
		t.Fatal("a stock config is stored in clear")
	}
}
