package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// ImportProducts adds the products in one transaction, leaving out every one
// whose title already exists (or repeats in the list). Imports of one instance
// queue, so two at once cannot both add the same title.
func (s *Store) ImportProducts(ctx context.Context, in []ProductInput) (created []int, skipped []string, err error) {
	created, skipped = []int{}, []string{}
	err = s.inTx(ctx, "import products", func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `select pg_advisory_xact_lock(hashtextextended('vpn.import:' || vpn_current_instance(), 0))`); err != nil {
			return err
		}
		for _, p := range in {
			var exists bool
			if err := tx.QueryRow(ctx, `select exists (select 1 from products where title = $1)`, p.Title).Scan(&exists); err != nil {
				return err
			}
			if exists {
				skipped = append(skipped, p.Title)
				continue
			}
			id, err := insertProduct(ctx, tx, p)
			if err != nil {
				return err
			}
			created = append(created, id)
		}
		return nil
	})
	return created, skipped, err
}
