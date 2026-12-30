package health_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/health"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/store"
)

type addressed struct {
	*fake.Panel
	state panel.SubState
}

func (a *addressed) SubscriptionAddress(context.Context) (string, panel.SubState) { return "", a.state }

// configsToo is a panel that also hands out configs.
type configsToo struct{ *addressed }

func (configsToo) ServesConfigs(context.Context) bool { return true }

// Configs are enough: no address is no longer a fault.
func TestAPanelThatGivesConfigsIsNotMarked(t *testing.T) {
	src := &memory{panels: map[int]*store.Panel{1: {ID: 1, Enabled: true, NoLinks: true}}}
	drv := configsToo{&addressed{Panel: fake.New(nil), state: panel.SubOff}}
	c := health.New(src, func(context.Context, store.Panel) (panel.Panel, error) { return drv, nil },
		time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.Sweep(context.Background())
	if src.get(1).NoLinks {
		t.Fatal("marked although it gives configs")
	}
}

func TestAPanelWithoutASubscriptionAddressIsMarked(t *testing.T) {
	now := time.Now()
	src := &memory{panels: map[int]*store.Panel{1: {ID: 1, Enabled: true}}}
	drv := &addressed{Panel: fake.New(nil), state: panel.SubOff}
	c := health.New(src, func(context.Context, store.Panel) (panel.Panel, error) { return drv, nil },
		func() time.Time { return now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	for _, want := range []struct {
		state  panel.SubState
		marked bool
	}{{panel.SubOff, true}, {panel.SubOK, false}, {panel.SubUnknown, true}} {
		drv.state = want.state
		c.Sweep(context.Background())
		if src.get(1).NoLinks != want.marked {
			t.Fatalf("%s: marked %v", want.state, src.get(1).NoLinks)
		}
		now = now.Add(2 * health.HealthyEvery)
	}
}
