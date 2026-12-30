package store

// Checking the lines of a sub before it is saved.

import (
	"context"
	"fmt"
	"slices"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// checkItems proves every line exists and its panel can serve a sub.
func (s *Store) checkItems(ctx context.Context, items []SubItem) error {
	panelItems, err := checkInfos(items)
	if err != nil {
		return err
	}
	if len(panelItems) > MaxSubItems {
		return ErrSubItem
	}
	configs, hosts, panels, err := s.subSources(ctx)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	only := map[int]int{} // the one config of a panel that keeps an account in one inbound
	for _, it := range panelItems {
		c, key, ok := lineOf(it, configs, hosts)
		if !ok || seen[key] {
			return ErrSubItem
		}
		seen[key] = true
		p := panels[c.PanelID]
		if p.Kind == panel.KindManual {
			return ErrSubManual
		}
		if p.Kind != panel.KindXUI || p.MultiInbound {
			continue
		}
		if other, had := only[p.ID]; had && other != c.ID {
			return ErrSubSingle
		}
		only[p.ID] = c.ID
	}
	return nil
}

// lineOf finds what a line names; key is the same for the same line.
func lineOf(it SubItem, configs map[int]Config, hosts map[int64]ConfigHost) (c Config, key string, ok bool) {
	c, ok = configs[it.ConfigID]
	if !ok || !slices.ContainsFunc(c.Listeners(), func(in panel.Inbound) bool { return in.Key == it.Inbound }) {
		return c, "", false
	}
	key = fmt.Sprintf("%d|%s|", it.ConfigID, it.Inbound)
	if it.HostID != nil {
		h, found := hosts[*it.HostID]
		if !found || h.ConfigID != it.ConfigID || h.Inbound != it.Inbound {
			return c, "", false
		}
		key += fmt.Sprint(*it.HostID)
	}
	return c, key, true
}

func (s *Store) subSources(ctx context.Context) (map[int]Config, map[int64]ConfigHost, map[int]Panel, error) {
	cs, err := s.Configs(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	hs, err := s.queryHosts(ctx, "")
	if err != nil {
		return nil, nil, nil, wrap("sub hosts", err)
	}
	ps, err := s.Panels(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	configs, hosts, panels := map[int]Config{}, map[int64]ConfigHost{}, map[int]Panel{}
	for _, c := range cs {
		configs[c.ID] = c
	}
	for _, h := range hs {
		hosts[h.ID] = h
	}
	for _, p := range ps {
		panels[p.ID] = p
	}
	return configs, hosts, panels, nil
}

// checkInfos validates the display lines and returns the other ones.
func checkInfos(items []SubItem) ([]SubItem, error) {
	var rest []SubItem
	for i, it := range items {
		if it.Info == nil {
			rest = append(rest, it)
			continue
		}
		if err := CheckInfo(it.Info.Text, i); err != nil {
			return nil, err
		}
	}
	if len(items)-len(rest) > MaxInfoLines {
		return nil, ErrSubInfoMany
	}
	return rest, nil
}
