package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Location is a place a customer picks; it is served by the configs assigned
// to it, and PanelIDs are their panels.
type Location struct {
	ID       int
	Label    string
	Sort     int
	Visible  bool
	PanelIDs []int
}

// LocationInput is the editable part of a location. PanelIDs nil leaves the
// configs as they are; a list puts every config of those panels into the
// location and takes all others out.
type LocationInput struct {
	Label    string
	Sort     int
	Visible  bool
	PanelIDs []int
}

const locationSelect = `select l.id, l.label, l.sort, l.visible,
	coalesce((select array_agg(distinct c.panel_id order by c.panel_id) from config_locations cl
		join configs c on c.instance_id = cl.instance_id and c.id = cl.config_id
		where cl.instance_id = l.instance_id and cl.location_id = l.id), '{}')
	from locations l`

func scanLocation(r pgx.Row) (Location, error) {
	var l Location
	err := r.Scan(&l.ID, &l.Label, &l.Sort, &l.Visible, &l.PanelIDs)
	return l, err
}

// CreateLocation adds a location with its panel set.
func (s *Store) CreateLocation(ctx context.Context, in LocationInput) (Location, error) {
	var id int
	err := s.inTx(ctx, "create location", func(tx pgx.Tx) error {
		if err := requireIDs(ctx, tx, "panels", in.PanelIDs); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `insert into locations (label, sort, visible) values ($1,$2,$3) returning id`,
			in.Label, in.Sort, in.Visible).Scan(&id); err != nil {
			return err
		}
		return setLocationPanels(ctx, tx, id, in.PanelIDs)
	})
	if err != nil {
		return Location{}, err
	}
	return s.Location(ctx, id)
}

func setLocationPanels(ctx context.Context, tx pgx.Tx, id int, panelIDs []int) error {
	if panelIDs == nil {
		return nil
	}
	ids := unique(panelIDs)
	if _, err := tx.Exec(ctx, `delete from config_locations cl using configs c
		where cl.config_id = c.id and cl.location_id = $1 and not (c.panel_id = any($2))`, id, ids); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `insert into config_locations (config_id, location_id)
		select id, $1 from configs where panel_id = any($2) on conflict do nothing`, id, ids); err != nil {
		return err
	}
	return mirrorAll(ctx, tx)
}

// UpdateLocation replaces the editable fields.
func (s *Store) UpdateLocation(ctx context.Context, id int, in LocationInput) (Location, error) {
	err := s.inTx(ctx, "update location", func(tx pgx.Tx) error {
		if err := requireIDs(ctx, tx, "panels", in.PanelIDs); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `select 1 from locations where id = $1 for update`, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update locations set label=$2, sort=$3, visible=$4 where id = $1`, id, in.Label, in.Sort, in.Visible)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return setLocationPanels(ctx, tx, id, in.PanelIDs)
	})
	if err != nil {
		return Location{}, err
	}
	return s.Location(ctx, id)
}

// Location returns one location or ErrNotFound.
func (s *Store) Location(ctx context.Context, id int) (Location, error) {
	l, err := scanLocation(s.pool.QueryRow(ctx, locationSelect+` where l.id = $1`, id))
	return l, wrap("location", err)
}

// Locations lists them in display order.
func (s *Store) Locations(ctx context.Context) ([]Location, error) {
	rows, err := s.pool.Query(ctx, locationSelect+` order by l.sort, l.id`)
	if err != nil {
		return nil, wrap("locations", err)
	}
	defer rows.Close()
	out := []Location{}
	for rows.Next() {
		l, err := scanLocation(rows)
		if err != nil {
			return nil, wrap("locations", err)
		}
		out = append(out, l)
	}
	return out, wrap("locations", rows.Err())
}

// DeleteLocation removes a location (its panel set and product links go with
// it; services keep their sold record with the location cleared).
func (s *Store) DeleteLocation(ctx context.Context, id int) error {
	return s.deleteByID(ctx, "locations", id)
}

func (s *Store) deleteByID(ctx context.Context, table string, id int) error {
	tag, err := s.pool.Exec(ctx, `delete from `+table+` where id = $1`, id)
	if err != nil {
		return wrap("delete "+table, err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("delete "+table, pgx.ErrNoRows)
	}
	return nil
}

// Category groups products in the shop.
type Category struct {
	ID      int
	Title   string
	Sort    int
	Visible bool
}

// CategoryInput is the editable part of a category.
type CategoryInput struct {
	Title   string
	Sort    int
	Visible bool
}

// CreateCategory adds a category.
func (s *Store) CreateCategory(ctx context.Context, in CategoryInput) (Category, error) {
	var c Category
	err := s.pool.QueryRow(ctx, `insert into categories (title, sort, visible) values ($1,$2,$3) returning id, title, sort, visible`,
		in.Title, in.Sort, in.Visible).Scan(&c.ID, &c.Title, &c.Sort, &c.Visible)
	return c, wrap("create category", err)
}

// UpdateCategory replaces the editable fields.
func (s *Store) UpdateCategory(ctx context.Context, id int, in CategoryInput) (Category, error) {
	var c Category
	err := s.pool.QueryRow(ctx, `update categories set title=$2, sort=$3, visible=$4 where id = $1 returning id, title, sort, visible`,
		id, in.Title, in.Sort, in.Visible).Scan(&c.ID, &c.Title, &c.Sort, &c.Visible)
	return c, wrap("update category", err)
}

// Categories lists them in display order.
func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	rows, err := s.pool.Query(ctx, `select id, title, sort, visible from categories order by sort, id`)
	if err != nil {
		return nil, wrap("categories", err)
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Title, &c.Sort, &c.Visible); err != nil {
			return nil, wrap("categories", err)
		}
		out = append(out, c)
	}
	return out, wrap("categories", rows.Err())
}

// DeleteCategory removes a category; its products stay, uncategorised. It is
// refused (ErrConflict) while a config serves that category only, because
// without it the config would serve every category.
func (s *Store) DeleteCategory(ctx context.Context, id int) error {
	return s.inTx(ctx, "delete category", func(tx pgx.Tx) error {
		var only bool
		err := tx.QueryRow(ctx, `select exists (select 1 from config_categories a where a.category_id = $1
			and not exists (select 1 from config_categories b where b.config_id = a.config_id and b.category_id <> $1))`, id).Scan(&only)
		if err != nil {
			return err
		}
		if only {
			return fmt.Errorf("%w: a config serves this category only", ErrConflict)
		}
		tag, err := tx.Exec(ctx, `delete from categories where id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return mirrorAll(ctx, tx)
	})
}
