package store

import (
	"context"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// The bot's code list (UX redesign, package B): numbered pages with a filter
// (everything, one folder, a search, only the stopped ones) and the numbers a
// list line shows. The panel has CodesPage (cursor paging, no filter); a chat
// list is read by page number, so it is its own query.

// CodeRow is a code as a list line shows it.
type CodeRow struct {
	ID         code.ID
	Slug       code.Slug
	Title      string
	Folder     string // folder id, "" for none
	Enabled    bool
	Items      int
	Deliveries int
	CreatedAt  time.Time
}

// CodeFilter narrows CodesList. The zero value lists everything.
type CodeFilter struct {
	// Query is text in the slug or title; data, never a pattern.
	Query string
	// Folder, when non-nil, keeps the codes directly in that folder ("" = in
	// no folder). A folder's list is in the admin's own order.
	Folder *string
	// Disabled keeps only the stopped codes.
	Disabled bool
}

// CodesList reads one page (offset, limit) of the filtered codes and how many
// match in all. Newest first, except inside a folder, where the order the
// admin set (sort_order) comes first.
func (s *Store) CodesList(ctx context.Context, f CodeFilter, offset, limit int) ([]CodeRow, int, error) {
	switch {
	case limit <= 0:
		limit = 8
	case limit > 100:
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	query := strings.TrimSpace(f.Query)
	like := "%" + escapeLike(strings.ToLower(query)) + "%"
	var folder any
	useFolder := f.Folder != nil
	if useFolder {
		folder = *f.Folder
	}
	const where = `
		 where ($1 = '' or c.title ilike $2 escape '\' or c.slug like $2 escape '\')
		   and (not $3::bool or c.folder_id is not distinct from nullif($4::text, ''))
		   and (not $5::bool or not c.enabled)`

	var total int
	if err := s.pool.QueryRow(ctx, `select count(*) from codes c`+where, query, like, useFolder, folder, f.Disabled).Scan(&total); err != nil {
		return nil, 0, wrap("list codes", err)
	}
	order := `c.created_at desc, c.id desc`
	if useFolder {
		order = `c.sort_order, c.created_at desc, c.id`
	}
	rows, err := s.pool.Query(ctx, `
		select c.id, c.slug, c.title, coalesce(c.folder_id, ''), c.enabled, c.created_at,
		       (select count(*) from code_items i where i.code_id = c.id),
		       (select count(*) from deliveries d where d.code_id = c.id)
		  from codes c`+where+`
		 order by `+order+` offset $6 limit $7`, query, like, useFolder, folder, f.Disabled, offset, limit)
	if err != nil {
		return nil, 0, wrap("list codes", err)
	}
	defer rows.Close()
	out := []CodeRow{}
	for rows.Next() {
		var r CodeRow
		if err := rows.Scan(&r.ID, &r.Slug, &r.Title, &r.Folder, &r.Enabled, &r.CreatedAt, &r.Items, &r.Deliveries); err != nil {
			return nil, 0, wrap("list codes", err)
		}
		out = append(out, r)
	}
	return out, total, wrap("list codes", rows.Err())
}

// SetCodeOrder numbers the given codes 0, 1, 2... in that order (sort_order),
// in one transaction. A caller passes every code of one folder, so the result
// is a clean order with no ties.
func (s *Store) SetCodeOrder(ctx context.Context, ids []code.ID) (rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "code.order", "", "")
		}
	}()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("order codes", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for i, id := range ids {
		if _, err := tx.Exec(ctx, `update codes set sort_order = $2, updated_at = now() where id = $1`, string(id), i); err != nil {
			return wrap("order codes", err)
		}
	}
	return wrap("order codes", tx.Commit(ctx))
}
