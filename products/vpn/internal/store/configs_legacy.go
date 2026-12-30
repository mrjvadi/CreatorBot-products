package store

// A bot of an older version reads panels.inbounds and location_panels from
// this same database. They are kept written from the configs, and configs are
// made from them for panels this version has not seen yet.

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

func implicit(kind string) bool { return kind == panel.KindHiddify || kind == panel.KindManual }

// initialRefs are the configs a new panel starts with.
func initialRefs(kind string, inbounds []string) []string {
	if implicit(kind) {
		return []string{panel.ImplicitRef}
	}
	return inbounds
}

// addConfigs adds enabled configs known only by their reference.
func addConfigs(ctx context.Context, tx pgx.Tx, panelID int, refs []string) error {
	for _, ref := range refs {
		if _, err := tx.Exec(ctx, `insert into configs (panel_id, remote_ref, enabled) values ($1,$2,true)
			on conflict (instance_id, panel_id, remote_ref) do nothing`, panelID, ref); err != nil {
			return err
		}
	}
	return nil
}

// AdoptConfigs makes configs for the panels that only have the old columns:
// each old inbound becomes an enabled config in the locations of its panel,
// and the panel's services are recorded on it. A shop sells after it exactly
// as before. Safe to call at every start.
func (s *Store) AdoptConfigs(ctx context.Context) error {
	return s.inTx(ctx, "adopt configs", func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `select id, kind, inbounds from panels where not configs_adopted for update`)
		if err != nil {
			return err
		}
		type old struct {
			id   int
			kind string
			in   []string
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (old, error) {
			var o old
			return o, r.Scan(&o.id, &o.kind, &o.in)
		})
		if err != nil {
			return err
		}
		for _, p := range list {
			if err := adopt(ctx, tx, p.id, p.kind, p.in); err != nil {
				return err
			}
		}
		return nil
	})
}

func adopt(ctx context.Context, tx pgx.Tx, id int, kind string, inbounds []string) error {
	refs := initialRefs(kind, inbounds)
	if kind == panel.KindMarzban && len(refs) == 0 {
		refs = []string{"vless"} // what the old driver joined when none was set
	}
	if err := addConfigs(ctx, tx, id, refs); err != nil {
		return err
	}
	for _, q := range []string{
		`insert into config_locations (config_id, location_id) select c.id, lp.location_id from configs c
			join location_panels lp on lp.instance_id = c.instance_id and lp.panel_id = c.panel_id where c.panel_id = $1 on conflict do nothing`,
		`insert into service_configs (service_id, config_id) select s.id, c.id from configs c
			join services s on s.instance_id = c.instance_id and s.panel_id = c.panel_id
			where c.panel_id = $1 and s.status <> 'removed' on conflict do nothing`,
		`update panels set configs_adopted = true where id = $1`,
	} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// legacyValue is how the old column names a config; "" for the implicit one.
func legacyValue(kind, ref string) string {
	switch {
	case implicit(kind):
		return ""
	case kind == panel.KindMarzban:
		proto, _, _ := strings.Cut(ref, "/")
		return proto
	}
	return ref
}

// validAt are, per location, the old values that an old bot may sell there: a
// value qualifies when every config it stands for is on, open to every
// category and in that location (an old bot knows no categories).
func validAt(kind string, configs []Config, locations []int) map[int][]string {
	covers := map[string][]Config{}
	var values []string
	for _, c := range configs {
		if c.Missing() {
			continue
		}
		v := legacyValue(kind, c.Ref)
		if _, ok := covers[v]; !ok {
			values = append(values, v)
		}
		covers[v] = append(covers[v], c)
	}
	out := map[int][]string{}
	for _, l := range locations {
		for _, v := range values {
			if !slices.ContainsFunc(covers[v], func(c Config) bool {
				return !c.Enabled || len(c.CategoryIDs) > 0 || !slices.Contains(c.LocationIDs, l)
			}) {
				out[l] = append(out[l], v)
			}
		}
	}
	return out
}

func subset(part, whole []string) bool {
	return !slices.ContainsFunc(part, func(v string) bool { return !slices.Contains(whole, v) })
}

// legacyColumns are what the old columns of a panel should say: the value of
// panels.inbounds and the locations listing the panel. It never names an
// inbound for a location it is not assigned to. locations are in shop order.
func legacyColumns(kind string, before []string, configs []Config, locations []int) (inbounds []string, at []int) {
	valid := validAt(kind, configs, locations)
	chosen := before
	if implicit(kind) {
		chosen = []string{""}
	} else if len(before) == 0 || !slices.ContainsFunc(locations, func(l int) bool { return subset(before, valid[l]) }) {
		chosen = commonValues(valid, locations)
		if kind == panel.KindXUI && len(chosen) > 1 {
			chosen = chosen[:1] // the old driver takes exactly one inbound
		}
	}
	if len(chosen) == 0 {
		return before, nil
	}
	for _, l := range locations {
		if subset(chosen, valid[l]) {
			at = append(at, l)
		}
	}
	if implicit(kind) {
		return before, at
	}
	return chosen, at
}

// commonValues are the values every location with any allows, else those of
// the first.
func commonValues(valid map[int][]string, locations []int) []string {
	var first, common []string
	for _, l := range locations {
		v := valid[l]
		if len(v) == 0 {
			continue
		}
		if first == nil {
			first, common = v, slices.Clone(v)
			continue
		}
		common = slices.DeleteFunc(common, func(x string) bool { return !slices.Contains(v, x) })
	}
	if len(common) > 0 {
		return common
	}
	return first
}

func mirrorPanel(ctx context.Context, tx pgx.Tx, panelID int) error {
	var kind string
	var before []string
	if err := tx.QueryRow(ctx, `select kind, inbounds from panels where id = $1 and configs_adopted`, panelID).Scan(&kind, &before); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	}
	configs, err := queryConfigs(ctx, tx, "where c.panel_id = $1", panelID)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `select id from locations order by sort, id`)
	if err != nil {
		return err
	}
	locations, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return err
	}
	inbounds, at := legacyColumns(kind, before, configs, locations)
	if at == nil {
		at = []int{} // a NULL list would remove nothing below
	}
	if _, err := tx.Exec(ctx, `update panels set inbounds = $2 where id = $1`, panelID, nonNil(inbounds)); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from location_panels where panel_id = $1 and not (location_id = any($2))`, panelID, at); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `insert into location_panels (location_id, panel_id) select unnest($2::int[]), $1 on conflict do nothing`, panelID, at)
	return err
}

func mirrorAll(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `select id from panels order by id`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := mirrorPanel(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}
