package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/features"

	"github.com/mrjvadi/products/vpn/internal/hostline"
	"github.com/mrjvadi/products/vpn/internal/panel"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// SubEntry is one usable line of a sub.
type SubEntry struct {
	Config  Config
	Inbound panel.Inbound
	Host    *hostline.Host // nil: the panel's own line
}

// Plan is a sub as it can be served now: its usable panel lines and, among
// them, its display lines.
type Plan struct {
	Lines []SubEntry
	Info  []PlacedInfo
}

// switchedOn reads one of the owner's switches.
func (s *Store) switchedOn(ctx context.Context, f features.Feature) (bool, error) {
	var v string
	err := s.pool.QueryRow(ctx, `select value from settings where key = $1`, f.SettingKey()).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return f.Default, nil
	}
	return v == "1", wrap("subs switch", err)
}

// SubFor is the usable lines of the sub a live service gets: its own, else its
// product's; none when the service has not started yet or lives on a stock
// panel. With subs switched off, only a service that already has accounts
// keeps its sub, so that nobody is cut off (SPEC-SUBS.md).
func (s *Store) SubFor(ctx context.Context, serviceID int64) (Plan, error) {
	on, err := s.switchedOn(ctx, switches.Subs())
	if err != nil {
		return Plan{}, err
	}
	if !on {
		var kept bool
		if err := s.pool.QueryRow(ctx, `select exists (select 1 from service_accounts where service_id = $1)`, serviceID).Scan(&kept); err != nil || !kept {
			return Plan{}, wrap("accounts of a service", err)
		}
	}
	var own, product int64
	err = s.pool.QueryRow(ctx, `select
		coalesce((select b.id from subs b where b.instance_id = v.instance_id and b.id = v.sub_id and b.enabled), 0),
		coalesce((select b.id from products p join subs b on b.instance_id = p.instance_id and b.id = p.sub_id
		 where p.instance_id = v.instance_id and p.id = v.product_id and b.enabled), 0)
		from services v join panels n on n.instance_id = v.instance_id and n.id = v.panel_id
		where v.id = $1 and v.status not in ('removed', 'on_hold') and n.kind <> 'manual'`, serviceID).Scan(&own, &product)
	if errors.Is(err, pgx.ErrNoRows) {
		return Plan{}, nil
	}
	if err != nil {
		return Plan{}, wrap("sub of a service", err)
	}
	var infoOnly Plan
	for _, id := range []int64{own, product} {
		if id == 0 {
			continue
		}
		plan, err := s.subPlan(ctx, id)
		if err != nil || len(plan.Lines) > 0 {
			return plan, err
		}
		if len(infoOnly.Info) == 0 {
			infoOnly = plan // display lines still stand beside the serving lines
		}
	}
	return infoOnly, nil
}

// ProductSub is the usable lines of a product's sub, none when it has none.
func (s *Store) ProductSub(ctx context.Context, productID int) ([]SubEntry, error) {
	on, err := s.switchedOn(ctx, switches.Subs())
	if err != nil || !on {
		return nil, err
	}
	var id int64
	err = s.pool.QueryRow(ctx, `select b.id from products p join subs b on b.instance_id = p.instance_id and b.id = p.sub_id
		where p.id = $1 and b.enabled`, productID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, wrap("sub of a product", err)
	}
	plan, err := s.subPlan(ctx, id)
	return plan.Lines, err
}

// subPlan resolves the lines of a sub, leaving out what cannot be served: a
// host or display line switched off, a config or an inbound its panel no longer
// lists. With no panel line left the sub is not usable at all.
func (s *Store) subPlan(ctx context.Context, id int64) (Plan, error) {
	items, err := s.subItems(ctx, id)
	if err != nil || len(items) == 0 {
		return Plan{}, err
	}
	configs, hosts, _, err := s.subSources(ctx)
	if err != nil {
		return Plan{}, err
	}
	info, err := s.switchedOn(ctx, switches.SubsInfo())
	if err != nil {
		return Plan{}, err
	}
	var out Plan
	for _, it := range items {
		if it.Info != nil {
			if info && it.Info.Enabled {
				out.Info = append(out.Info, PlacedInfo{After: len(out.Lines), Text: it.Info.Text})
			}
			continue
		}
		if e, ok := entryOf(it, configs, hosts); ok {
			out.Lines = append(out.Lines, e)
		}
	}
	return out, nil
}

func entryOf(it SubItem, configs map[int]Config, hosts map[int64]ConfigHost) (SubEntry, bool) {
	c, ok := configs[it.ConfigID]
	if !ok || c.Missing() {
		return SubEntry{}, false
	}
	e := SubEntry{Config: c}
	if it.HostID != nil {
		h, ok := hosts[*it.HostID]
		if !ok || !h.Enabled {
			return SubEntry{}, false
		}
		e.Host = &h.Host
	}
	for _, in := range c.Listeners() {
		if in.Key == it.Inbound {
			e.Inbound = in
			return e, true
		}
	}
	return SubEntry{}, false
}
