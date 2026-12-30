package monitor_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/health"
	"github.com/mrjvadi/products/vpn/internal/monitor"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestManyReadersAskAPanelOnceInTheCacheTime(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	drv := fake.New(clock)
	if _, err := drv.CreateUser(ctx, panel.CreateRequest{Username: "user_one"}); err != nil {
		t.Fatal(err)
	}
	drv.Online("user_one", clock(), "1.1.1.1")
	m := monitor.New(monitor.Options{Now: clock, Class: health.Class,
		Panels: func(context.Context) ([]store.Panel, error) {
			return []store.Panel{{ID: 1, Name: "de", Enabled: true}, {ID: 2, Name: "off"}}, nil
		},
		Open: func(context.Context, store.Panel) (panel.Panel, error) { return drv, nil }})
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := m.Snapshot(ctx)
			if err != nil || len(s.Panels) != 2 || !s.Panels[0].Up || s.Panels[0].Online == nil || *s.Panels[0].Online != 1 || s.Panels[1].Up {
				t.Error(err, s)
			}
		}()
	}
	wg.Wait()
	if drv.Calls("ListUsers") != 1 {
		t.Fatal("asked", drv.Calls("ListUsers"))
	}
	mu.Lock()
	now = now.Add(monitor.TTL)
	mu.Unlock()
	drv.Fail(panel.ErrUnavailable)
	s, _ := m.Snapshot(ctx)
	if drv.Calls("ListUsers") != 2 || s.Panels[0].Up || s.Panels[0].Error != "unavailable" {
		t.Fatal(s)
	}
}
