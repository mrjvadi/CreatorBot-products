package store

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/vpn/internal/panel"
)

// MaxSubItems bounds the lines of one sub.
const MaxSubItems = 50

// SubItem is one line of a sub: an inbound of a config, with one of our hosts
// (HostID) or the panel's own line (nil). With Info it is a display line and
// names no panel.
type SubItem struct {
	ConfigID int       `json:"config_id"`
	Inbound  string    `json:"inbound"`
	HostID   *int64    `json:"host_id"`
	Info     *InfoLine `json:"info,omitempty"`
}

// Sub is a group of lines that products and services can be given.
type Sub struct {
	ID         int64
	Name       string
	Enabled    bool
	Items      []SubItem // in the order of the feed
	ProductIDs []int
	Services   int // live services that chose it themselves
}

// Subs lists every sub with its lines and who uses it.
func (s *Store) Subs(ctx context.Context) ([]Sub, error) {
	rows, err := s.pool.Query(ctx, `select b.id, b.name, b.enabled,
		array(select p.id from products p where p.instance_id = b.instance_id and p.sub_id = b.id order by 1),
		(select count(*) from services v where v.instance_id = b.instance_id and v.sub_id = b.id)
		from subs b order by b.id`)
	if err != nil {
		return nil, wrap("subs", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Sub, error) {
		v := Sub{Items: []SubItem{}}
		err := r.Scan(&v.ID, &v.Name, &v.Enabled, &v.ProductIDs, &v.Services)
		return v, err
	})
	if err != nil {
		return nil, wrap("subs", err)
	}
	for i := range out {
		if out[i].Items, err = s.subItems(ctx, out[i].ID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Store) subItems(ctx context.Context, id int64) ([]SubItem, error) {
	rows, err := s.pool.Query(ctx, `select config_id, inbound, host_id, text, enabled from (
			select sort, 0 as kind, id, config_id, inbound, host_id, null::text as text, null::boolean as enabled
			from sub_items where sub_id = $1
			union all
			select sort, 1, id, 0, '', null, text, enabled from sub_info_lines where sub_id = $1
		) l order by sort, kind, id`, id)
	if err != nil {
		return nil, wrap("sub items", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (SubItem, error) {
		var v SubItem
		var text *string
		var enabled *bool
		err := r.Scan(&v.ConfigID, &v.Inbound, &v.HostID, &text, &enabled)
		if err == nil && text != nil {
			v.Info = &InfoLine{Text: *text, Enabled: *enabled}
		}
		return v, err
	})
	return out, wrap("sub items", err)
}

// SubInput is what an admin saves. ProductIDs are the products that use the
// sub from now on; a product has one sub, so it moves here from another.
type SubInput struct {
	Name       string
	Enabled    bool
	Items      []SubItem
	ProductIDs []int
}

// Why a sub is refused; each wraps ErrInvalid.
var (
	ErrSubName   = fmt.Errorf("%w: the sub needs a name of 1 to 64 characters", ErrInvalid)
	ErrSubItem   = fmt.Errorf("%w: a line of the sub does not exist", ErrInvalid)
	ErrSubManual = fmt.Errorf("%w: a stock panel cannot be in a sub", ErrInvalid)
	ErrSubSingle = fmt.Errorf("%w: this panel holds an account in one inbound only", ErrInvalid)
)

// SaveSub creates (id 0) or replaces a sub.
func (s *Store) SaveSub(ctx context.Context, id int64, in SubInput) (int64, error) {
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 64 {
		return 0, ErrSubName
	}
	if err := s.checkItems(ctx, in.Items); err != nil {
		return 0, err
	}
	err := s.inTx(ctx, "save sub", func(tx pgx.Tx) error {
		if err := requireIDs(ctx, tx, "products", in.ProductIDs); err != nil {
			return err
		}
		var err error
		if id == 0 {
			err = tx.QueryRow(ctx, `insert into subs (name, enabled) values ($1, $2) returning id`, in.Name, in.Enabled).Scan(&id)
		} else {
			err = tx.QueryRow(ctx, `update subs set name = $2, enabled = $3, updated_at = now() where id = $1 returning id`,
				id, in.Name, in.Enabled).Scan(&id)
		}
		if err != nil {
			return err
		}
		return replaceSubRows(ctx, tx, id, in)
	})
	return id, err
}

func replaceSubRows(ctx context.Context, tx pgx.Tx, id int64, in SubInput) error {
	if _, err := tx.Exec(ctx, `delete from sub_items where sub_id = $1`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from sub_info_lines where sub_id = $1`, id); err != nil {
		return err
	}
	for i, it := range in.Items {
		if err := insertLine(ctx, tx, id, i, it); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `update products set sub_id = null where sub_id = $1 and not (id = any($2))`, id, ints(in.ProductIDs)); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `update products set sub_id = $1 where id = any($2)`, id, ints(in.ProductIDs))
	return err
}

func insertLine(ctx context.Context, tx pgx.Tx, sub int64, sort int, it SubItem) error {
	if it.Info != nil {
		return insertInfo(ctx, tx, sub, sort, *it.Info)
	}
	_, err := tx.Exec(ctx, `insert into sub_items (sub_id, sort, config_id, inbound, host_id) values ($1, $2, $3, $4, $5)`,
		sub, sort, it.ConfigID, it.Inbound, it.HostID)
	return err
}

// ints is never nil: a nil slice is sent as null, which matches nothing.
func ints(in []int) []int { return append([]int{}, in...) }

// DeleteSub removes a sub nobody uses; one in use is ErrConflict.
func (s *Store) DeleteSub(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `delete from subs where id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return wrap("delete sub", err)
}

// SetServiceSub gives a service a sub of its own; nil goes back to its
// product's. A service on a stock panel cannot have one.
func (s *Store) SetServiceSub(ctx context.Context, serviceID int64, subID *int64) error {
	return s.inTx(ctx, "set service sub", func(tx pgx.Tx) error {
		if subID != nil {
			var n int
			if err := tx.QueryRow(ctx, `select count(*) from subs where id = $1`, *subID).Scan(&n); err != nil {
				return err
			}
			var kind string
			err := tx.QueryRow(ctx, `select p.kind from services v join panels p on p.instance_id = v.instance_id and p.id = v.panel_id
				where v.id = $1 and v.status <> 'removed'`, serviceID).Scan(&kind)
			if err != nil {
				return err
			}
			if n == 0 || kind == panel.KindManual {
				return ErrSubManual
			}
		}
		tag, err := tx.Exec(ctx, `update services set sub_id = $2 where id = $1 and status <> 'removed'`, serviceID, subID)
		if err == nil && tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return err
	})
}

// ServiceSubChoice is the service's own sub, nil when it follows its product.
func (s *Store) ServiceSubChoice(ctx context.Context, serviceID int64) (*int64, error) {
	var id *int64
	err := s.pool.QueryRow(ctx, `select sub_id from services where id = $1`, serviceID).Scan(&id)
	return id, wrap("service sub", err)
}

// ProductSubs is the sub of each product that has one.
func (s *Store) ProductSubs(ctx context.Context) (map[int]int64, error) {
	rows, err := s.pool.Query(ctx, `select id, sub_id from products where sub_id is not null`)
	if err != nil {
		return nil, wrap("product subs", err)
	}
	defer rows.Close()
	out := map[int]int64{}
	for rows.Next() {
		var p int
		var sub int64
		if err := rows.Scan(&p, &sub); err != nil {
			return nil, wrap("product subs", err)
		}
		out[p] = sub
	}
	return out, wrap("product subs", rows.Err())
}
