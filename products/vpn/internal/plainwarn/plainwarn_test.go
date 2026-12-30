package plainwarn_test

import (
	"context"
	"log/slog"
	"testing"

	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/plainwarn"
	"github.com/mrjvadi/products/vpn/internal/store"
)

type memory struct {
	panels   []store.Panel
	bases    map[int]string
	settings map[string]string
}

func (m *memory) Panels(context.Context) ([]store.Panel, error) { return m.panels, nil }
func (m *memory) PanelConfig(_ context.Context, id int) (panel.Config, error) {
	return panel.Config{BaseURL: m.bases[id]}, nil
}
func (m *memory) Settings(context.Context) (map[string]string, error) { return m.settings, nil }
func (m *memory) SetSetting(_ context.Context, k, v string) error {
	m.settings[k] = v
	return nil
}

func TestEachPlainPanelIsToldAboutOnce(t *testing.T) {
	m := &memory{settings: map[string]string{}, bases: map[int]string{1: "http://a.example:8000", 2: "https://b.example", 3: "http://c.example", 4: "http://d.example"},
		panels: []store.Panel{{ID: 1, Name: "a", Kind: panel.KindMarzban, Enabled: true}, {ID: 2, Name: "b", Kind: panel.KindMarzban, Enabled: true},
			{ID: 3, Name: "c", Kind: panel.KindMarzban}, {ID: 4, Name: "d", Kind: panel.KindManual, Enabled: true}}}
	told := 0
	w := plainwarn.Warner{Store: m, Log: slog.New(slog.DiscardHandler),
		Alert: func(context.Context, func(context.Context) string) { told++ }}
	for range 3 {
		w.Sweep(context.Background())
	}
	if told != 1 {
		t.Fatalf("told %d times", told)
	}
	m.panels[2].Enabled = true // switched on later
	w.Sweep(context.Background())
	w.Sweep(context.Background())
	if told != 2 {
		t.Fatalf("told %d times after another panel was switched on", told)
	}
}
