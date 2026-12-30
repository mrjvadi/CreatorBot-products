package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Product is one sellable plan. VolumeGB nil means unlimited traffic.
type Product struct {
	ID          int
	CategoryID  *int
	Title       string
	VolumeGB    *int
	Days        int
	PriceMinor  int64
	Currency    string
	UserLimit   int
	Visible     bool
	Sort        int
	LocationIDs []int
}

// ProductInput is the editable part of a product.
type ProductInput struct {
	CategoryID  *int
	Title       string
	VolumeGB    *int
	Days        int
	PriceMinor  int64
	Currency    string
	UserLimit   int
	Visible     bool
	Sort        int
	LocationIDs []int
}

const productSelect = `select p.id, p.category_id, p.title, p.volume_gb, p.days, p.price_minor, p.currency, p.user_limit, p.visible, p.sort,
	coalesce(array_agg(pl.location_id order by pl.location_id) filter (where pl.location_id is not null), '{}')
	from products p left join product_locations pl on pl.instance_id = p.instance_id and pl.product_id = p.id`

func scanProduct(r pgx.Row) (Product, error) {
	var p Product
	err := r.Scan(&p.ID, &p.CategoryID, &p.Title, &p.VolumeGB, &p.Days, &p.PriceMinor, &p.Currency, &p.UserLimit,
		&p.Visible, &p.Sort, &p.LocationIDs)
	return p, err
}

func setProductLocations(ctx context.Context, tx pgx.Tx, id int, locationIDs []int) error {
	if _, err := tx.Exec(ctx, `delete from product_locations where product_id = $1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `insert into product_locations (product_id, location_id) select $1, unnest($2::int[])`, id, unique(locationIDs))
	return err
}

func checkProductRefs(ctx context.Context, tx pgx.Tx, in ProductInput) error {
	if err := requireIDs(ctx, tx, "locations", in.LocationIDs); err != nil {
		return err
	}
	if in.CategoryID != nil {
		return requireIDs(ctx, tx, "categories", []int{*in.CategoryID})
	}
	return nil
}

func insertProduct(ctx context.Context, tx pgx.Tx, in ProductInput) (int, error) {
	if err := checkProductRefs(ctx, tx, in); err != nil {
		return 0, err
	}
	var id int
	err := tx.QueryRow(ctx, `insert into products (category_id, title, volume_gb, days, price_minor, currency, user_limit, visible, sort)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9) returning id`,
		in.CategoryID, in.Title, in.VolumeGB, in.Days, in.PriceMinor, in.Currency, in.UserLimit, in.Visible, in.Sort).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, setProductLocations(ctx, tx, id, in.LocationIDs)
}

// CreateProduct adds a product with its location set.
func (s *Store) CreateProduct(ctx context.Context, in ProductInput) (Product, error) {
	var id int
	err := s.inTx(ctx, "create product", func(tx pgx.Tx) error {
		var err error
		id, err = insertProduct(ctx, tx, in)
		return err
	})
	if err != nil {
		return Product{}, err
	}
	return s.Product(ctx, id)
}

// UpdateProduct replaces the editable fields and the location set. Services
// already sold keep the snapshot taken at their sale.
func (s *Store) UpdateProduct(ctx context.Context, id int, in ProductInput) (Product, error) {
	err := s.inTx(ctx, "update product", func(tx pgx.Tx) error {
		if err := checkProductRefs(ctx, tx, in); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `update products set category_id=$2, title=$3, volume_gb=$4, days=$5, price_minor=$6, currency=$7,
			user_limit=$8, visible=$9, sort=$10, updated_at=now() where id = $1`,
			id, in.CategoryID, in.Title, in.VolumeGB, in.Days, in.PriceMinor, in.Currency, in.UserLimit, in.Visible, in.Sort)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return pgx.ErrNoRows
		}
		return setProductLocations(ctx, tx, id, in.LocationIDs)
	})
	if err != nil {
		return Product{}, err
	}
	return s.Product(ctx, id)
}

// Product returns one product or ErrNotFound.
func (s *Store) Product(ctx context.Context, id int) (Product, error) {
	p, err := scanProduct(s.pool.QueryRow(ctx, productSelect+` where p.id = $1 group by p.instance_id, p.id`, id))
	return p, wrap("product", err)
}

// Products lists them in display order.
func (s *Store) Products(ctx context.Context) ([]Product, error) {
	rows, err := s.pool.Query(ctx, productSelect+` group by p.instance_id, p.id order by p.sort, p.id`)
	if err != nil {
		return nil, wrap("products", err)
	}
	defer rows.Close()
	out := []Product{}
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, wrap("products", err)
		}
		out = append(out, p)
	}
	return out, wrap("products", rows.Err())
}

// DeleteProduct removes a product; services and orders keep their record.
func (s *Store) DeleteProduct(ctx context.Context, id int) error {
	return s.deleteByID(ctx, "products", id)
}
