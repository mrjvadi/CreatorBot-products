package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// Config is one thing of a panel that is sold: an inbound, a group, a service
// or the panel itself. CategoryIDs empty means every category.
type Config struct {
	ID, PanelID              int
	Ref, Title, Detail       string
	Protocol, Network        string
	Security                 string
	Port                     int
	Inbounds                 []panel.Inbound
	Enabled                  bool
	MissingSince             *time.Time
	LocationIDs, CategoryIDs []int
}

// Listeners are the config's inbounds; a panel that names none has the config
// itself as its one inbound, with key "".
func (c Config) Listeners() []panel.Inbound {
	if len(c.Inbounds) > 0 {
		return c.Inbounds
	}
	in := panel.Inbound{Name: c.Title, Network: c.Network, Security: c.Security, Port: c.Port}
	if c.Protocol != "group" && c.Protocol != "service" {
		in.Protocol = c.Protocol
	}
	return []panel.Inbound{in}
}

// Missing: the panel no longer lists it.
func (c Config) Missing() bool { return c.MissingSince != nil }

// Serves reports whether the config sells to a product of category (0: a sale
// without a category, which only an unrestricted config takes).
func (c Config) Serves(category int) bool {
	if len(c.CategoryIDs) == 0 {
		return true
	}
	for _, id := range c.CategoryIDs {
		if id == category {
			return true
		}
	}
	return false
}

const configSelect = `select c.id, c.panel_id, c.remote_ref, c.title, c.detail, c.protocol, c.network, c.security, c.port,
	c.inbounds, c.enabled, c.missing_since,
	array(select location_id from config_locations l where l.instance_id = c.instance_id and l.config_id = c.id order by 1),
	array(select category_id from config_categories k where k.instance_id = c.instance_id and k.config_id = c.id order by 1)
	from configs c`

// querier is a pool or a transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func queryConfigs(ctx context.Context, q querier, where string, args ...any) ([]Config, error) {
	rows, err := q.Query(ctx, configSelect+` `+where+` order by c.panel_id, c.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Config{}
	for rows.Next() {
		var c Config
		if err := rows.Scan(&c.ID, &c.PanelID, &c.Ref, &c.Title, &c.Detail, &c.Protocol, &c.Network, &c.Security, &c.Port,
			&c.Inbounds, &c.Enabled, &c.MissingSince, &c.LocationIDs, &c.CategoryIDs); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Configs lists every config of every panel.
func (s *Store) Configs(ctx context.Context) ([]Config, error) {
	out, err := queryConfigs(ctx, s.pool, "")
	return out, wrap("configs", err)
}

// Config returns one config or ErrNotFound.
func (s *Store) Config(ctx context.Context, id int) (Config, error) {
	out, err := queryConfigs(ctx, s.pool, "where c.id = $1", id)
	if err == nil && len(out) == 0 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		return Config{}, wrap("config", err)
	}
	return out[0], nil
}

// ServiceConfigs are the configs a service's account was made in.
func (s *Store) ServiceConfigs(ctx context.Context, serviceID int64) ([]Config, error) {
	out, err := queryConfigs(ctx, s.pool, `where exists (select 1 from service_configs sc
		where sc.instance_id = c.instance_id and sc.config_id = c.id and sc.service_id = $1)`, serviceID)
	return out, wrap("service configs", err)
}

// Offer is a panel that can sell at a location, with its configs there.
type Offer struct {
	Panel   Panel
	Configs []Config
}

// Offers are the enabled panels whose last check passed (V1), each with the
// enabled, still listed configs it has in the location.
func (s *Store) Offers(ctx context.Context, locationID int) ([]Offer, error) {
	panels, err := s.SellablePanels(ctx, locationID)
	if err != nil {
		return nil, err
	}
	configs, err := queryConfigs(ctx, s.pool, `where c.enabled and c.missing_since is null and exists (select 1 from config_locations l
		where l.instance_id = c.instance_id and l.config_id = c.id and l.location_id = $1)`, locationID)
	if err != nil {
		return nil, wrap("offers", err)
	}
	out := []Offer{}
	for _, p := range panels {
		o := Offer{Panel: p}
		for _, c := range configs {
			if c.PanelID == p.ID {
				o.Configs = append(o.Configs, c)
			}
		}
		if len(o.Configs) > 0 {
			out = append(out, o)
		}
	}
	return out, nil
}

// ConfigPatch changes assignments; a nil field is left alone. Set replaces the
// whole set, Add and Remove change it.
type ConfigPatch struct {
	Enabled                            *bool
	SetLocations, AddLocations, Remove []int
	SetCategories, AddCategories       []int
	RemoveCategories                   []int
}

// UpdateConfigs applies one patch to several configs, all or none.
func (s *Store) UpdateConfigs(ctx context.Context, ids []int, p ConfigPatch) error {
	return s.inTx(ctx, "update configs", func(tx pgx.Tx) error {
		if err := requireIDs(ctx, tx, "configs", ids); err != nil {
			return err
		}
		if err := requireIDs(ctx, tx, "locations", append(append([]int{}, p.SetLocations...), p.AddLocations...)); err != nil {
			return err
		}
		if err := requireIDs(ctx, tx, "categories", append(append([]int{}, p.SetCategories...), p.AddCategories...)); err != nil {
			return err
		}
		if p.Enabled != nil {
			if _, err := tx.Exec(ctx, `update configs set enabled = $2 where id = any($1)`, ids, *p.Enabled); err != nil {
				return err
			}
		}
		if err := patchLinks(ctx, tx, "config_locations", "location_id", ids, p.SetLocations, p.AddLocations, p.Remove); err != nil {
			return err
		}
		if err := patchLinks(ctx, tx, "config_categories", "category_id", ids, p.SetCategories, p.AddCategories, p.RemoveCategories); err != nil {
			return err
		}
		return mirrorAll(ctx, tx)
	})
}

// patchLinks changes one link table; table and column are constants of the caller.
func patchLinks(ctx context.Context, tx pgx.Tx, table, column string, ids, set, add, remove []int) error {
	if set != nil {
		if _, err := tx.Exec(ctx, `delete from `+table+` where config_id = any($1) and not (`+column+` = any($2))`, ids, set); err != nil {
			return err
		}
		add = append(append([]int{}, add...), set...)
	}
	if len(remove) > 0 {
		if _, err := tx.Exec(ctx, `delete from `+table+` where config_id = any($1) and `+column+` = any($2)`, ids, remove); err != nil {
			return err
		}
	}
	if len(add) == 0 {
		return nil
	}
	_, err := tx.Exec(ctx, `insert into `+table+` (config_id, `+column+`) select c, x from unnest($1::int[]) c, unnest($2::int[]) x
		on conflict do nothing`, ids, unique(add))
	return err
}
