package health_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/products/vpn/internal/health"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/panel/fake"
	"github.com/mrjvadi/products/vpn/internal/store"
)

func TestBackoffDoublesFromTheFirstRetryAndStopsAtTheCap(t *testing.T) {
	want := map[int]time.Duration{0: time.Minute, 1: 20 * time.Second, 2: 40 * time.Second, 3: 80 * time.Second,
		4: 160 * time.Second, 5: 320 * time.Second, 6: 10 * time.Minute, 50: 10 * time.Minute}
	for streak, d := range want {
		if got := health.Backoff(streak); got != d {
			t.Errorf("Backoff(%d) = %v, want %v", streak, got, d)
		}
	}
}

func TestAFailureIsNamedByItsClassNeverByThePanelsWords(t *testing.T) {
	cases := map[string]error{
		"auth": panel.ErrAuth, "unavailable": panel.ErrUnavailable, "rejected": panel.ErrRejected,
		"out_of_stock": panel.ErrOutOfStock, "other": errors.New("boom"),
		"outgoing": fmt.Errorf("%w: %w", panel.ErrUnavailable, panel.ErrOutgoing),
	}
	for want, err := range cases {
		if got := health.Class(errors.Join(errors.New("detail"), err)); got != want {
			t.Errorf("Class(%v) = %q, want %q", err, got, want)
		}
	}
}

// memory is a Source that keeps panels in a map.
type memory struct {
	mu     sync.Mutex
	panels map[int]*store.Panel
}

func (m *memory) DuePanels(_ context.Context, now time.Time) ([]store.Panel, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.Panel
	for _, p := range m.panels {
		if p.Enabled && (p.NextCheckAt == nil || !p.NextCheckAt.After(now)) {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (m *memory) SetHealth(_ context.Context, id int, r store.HealthResult) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.panels[id]
	p.Health, p.HealthError, p.FailStreak, p.NextCheckAt = store.HealthUnhealthy, r.ErrClass, r.FailStreak, &r.NextAt
	if r.Healthy {
		p.Health = store.HealthHealthy
	}
	return nil
}

func (m *memory) PostponeCheck(_ context.Context, id int, next time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.panels[id].NextCheckAt = &next
	return nil
}

func (m *memory) SetNoLinks(_ context.Context, id int, no bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.panels[id].NoLinks = no
	return nil
}

func (m *memory) SyncConfigs(context.Context, int, panel.Inventory, time.Time) error { return nil }

func (m *memory) get(id int) store.Panel {
	m.mu.Lock()
	defer m.mu.Unlock()
	return *m.panels[id]
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func rig(t *testing.T) (*health.Checker, *memory, *fake.Panel, *clock) {
	t.Helper()
	fp := fake.New(nil)
	src := &memory{panels: map[int]*store.Panel{
		1: {ID: 1, Name: "de-1", Enabled: true, Health: store.HealthUnknown},
		2: {ID: 2, Name: "off", Enabled: false, Health: store.HealthUnknown},
	}}
	clk := &clock{t: time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)}
	open := func(_ context.Context, p store.Panel) (panel.Panel, error) {
		if p.ID != 1 {
			t.Errorf("a panel that is off was opened: %d", p.ID)
		}
		return fp, nil
	}
	return health.New(src, open, clk.now, slog.New(slog.NewTextHandler(io.Discard, nil))), src, fp, clk
}

func TestNoOutgoingServerLeavesAPanelAsItWas(t *testing.T) {
	ctx := context.Background()
	c, src, fp, clk := rig(t)
	c.Sweep(ctx)
	fp.Fail(fmt.Errorf("%w: %w", panel.ErrUnavailable, panel.ErrOutgoing))
	clk.t = clk.t.Add(time.Minute)
	c.Sweep(ctx)
	p := src.get(1)
	if p.Health != store.HealthHealthy || p.FailStreak != 0 || p.HealthError != "" || !p.NextCheckAt.Equal(clk.t.Add(health.FirstRetry)) {
		t.Fatalf("an unreachable exit changed the panel: %+v", p)
	}
}

// V1: a panel is healthy only while its last check passed.
func TestAPanelTurnsUnhealthyOnAFailedCheckAndBacksOffUntilItRecovers(t *testing.T) {
	ctx := context.Background()
	c, src, fp, clk := rig(t)
	if n := c.Sweep(ctx); n != 1 || src.get(1).Health != store.HealthHealthy {
		t.Fatalf("first sweep: %d checked, %+v", n, src.get(1))
	}
	if n := c.Sweep(ctx); n != 0 {
		t.Fatalf("a healthy panel was checked again at once: %d", n)
	}
	fp.Fail(panel.ErrUnavailable)
	clk.t = clk.t.Add(time.Minute)
	c.Sweep(ctx)
	p := src.get(1)
	if p.Health != store.HealthUnhealthy || p.HealthError != "unavailable" || p.FailStreak != 1 {
		t.Fatalf("after one failure: %+v", p)
	}
	clk.t = clk.t.Add(19 * time.Second) // inside the first retry wait
	if n := c.Sweep(ctx); n != 0 {
		t.Fatalf("checked inside the backoff: %d", n)
	}
	clk.t = clk.t.Add(2 * time.Second)
	c.Sweep(ctx)
	if p = src.get(1); p.FailStreak != 2 || !p.NextCheckAt.Equal(clk.t.Add(40*time.Second)) {
		t.Fatalf("the wait did not double: %+v", p)
	}
	fp.Fail(nil)
	clk.t = clk.t.Add(time.Minute)
	c.Sweep(ctx)
	if p = src.get(1); p.Health != store.HealthHealthy || p.FailStreak != 0 || p.HealthError != "" {
		t.Fatalf("after recovery: %+v", p)
	}
}

func TestACredentialsProblemIsAConfigFailureAndAShutdownIsNotAnOutage(t *testing.T) {
	ctx := context.Background()
	fp := fake.New(nil)
	src := &memory{panels: map[int]*store.Panel{1: {ID: 1, Enabled: true, Health: store.HealthHealthy}}}
	broken := true
	open := func(context.Context, store.Panel) (panel.Panel, error) {
		if broken {
			return nil, errors.New("cannot open the sealed credentials")
		}
		return fp, nil
	}
	c := health.New(src, open, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.Sweep(ctx)
	if p := src.get(1); p.Health != store.HealthUnhealthy || p.HealthError != "config" {
		t.Fatalf("%+v", p)
	}
	// a cancelled context records nothing
	broken = false
	src.panels[1].NextCheckAt = nil
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	c.Sweep(cancelled)
	if p := src.get(1); p.HealthError != "config" {
		t.Fatalf("a shutdown overwrote the state: %+v", p)
	}
}
