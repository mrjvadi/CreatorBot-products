package manual_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/manual"
	"github.com/mrjvadi/products/vpn/internal/panel/paneltest"
)

func TestManualKeepsToTheLifecycleContract(t *testing.T) {
	p, err := manual.New(manual.NewMemory("vless://one", "vless://two"))
	if err != nil {
		t.Fatal(err)
	}
	paneltest.Lifecycle(t, paneltest.Fixture{Panel: p, NoEnforce: true})
}

func TestManualHandsEachConfigToOneBuyerOnly(t *testing.T) {
	const configs, buyers = 5, 40
	var pool []string
	for i := range configs {
		pool = append(pool, fmt.Sprintf("vless://cfg-%d", i))
	}
	stock := manual.NewMemory(pool...)
	p, _ := manual.New(stock)
	var wg sync.WaitGroup
	got := make(chan string, buyers)
	outOfStock := make(chan struct{}, buyers)
	for i := range buyers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			u, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: fmt.Sprintf("buyer_%02d", i)})
			switch {
			case err == nil:
				got <- u.Links[0]
			case errors.Is(err, panel.ErrOutOfStock):
				outOfStock <- struct{}{}
			default:
				t.Errorf("buyer %d: %v", i, err)
			}
		}()
	}
	wg.Wait()
	close(got)
	seen := map[string]bool{}
	for c := range got {
		if seen[c] {
			t.Fatalf("config %s was sold twice", c)
		}
		seen[c] = true
	}
	if len(seen) != configs || len(outOfStock) != buyers-configs {
		t.Fatalf("sold %d (want %d), refused %d (want %d)", len(seen), configs, len(outOfStock), buyers-configs)
	}
}

func TestAnEmptyStockIsADownPanel(t *testing.T) {
	p, _ := manual.New(manual.NewMemory("vless://only"))
	if err := p.Health(t.Context()); err != nil {
		t.Fatalf("health with stock: %v", err)
	}
	if _, err := p.CreateUser(t.Context(), panel.CreateRequest{Username: "bob_02"}); err != nil {
		t.Fatal(err)
	}
	if err := p.Health(t.Context()); !errors.Is(err, panel.ErrOutOfStock) {
		t.Fatalf("health with an empty stock = %v, want ErrOutOfStock", err)
	}
}

func TestManualNeedsAStock(t *testing.T) {
	if _, err := manual.New(nil); !errors.Is(err, panel.ErrRejected) {
		t.Fatalf("err = %v", err)
	}
}
