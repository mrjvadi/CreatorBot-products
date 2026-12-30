package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Folders (Lane F, migration 0006): a tree that groups codes.
//
// Every change reads the whole tree and writes under one transaction that
// first locks the instance's folder rows (select ... for update), so two
// admins reordering or moving at once are serialised and each sees the other's
// result. The rules live in code.Tree; the trigger from 0006 is the backstop.

// ErrFolderNotEmpty is returned by DeleteFolder in forbid mode when the folder
// still has subfolders or codes.
var ErrFolderNotEmpty = fmt.Errorf("the folder is not empty: %w", ErrConflict)

// FolderRow is a folder with the numbers a listing shows.
type FolderRow struct {
	code.Folder
	// Codes is the number of codes directly in this folder.
	Codes     int
	CreatedAt time.Time
	UpdatedAt time.Time
}

// FolderTreeView is every folder plus the codes that are in no folder.
type FolderTreeView struct {
	Folders   []FolderRow
	RootCodes int
}

// FolderCode is a code as a folder lists it.
type FolderCode struct {
	ID      code.ID
	Slug    code.Slug
	Title   string
	Items   int
	Enabled bool
}

// DeleteResult says what a delete did.
type DeleteResult struct {
	// RemovedFolders counts the folders deleted (the folder and, in cascade
	// mode, everything under it).
	RemovedFolders int
	// MovedFolders counts subfolders that moved up (parent mode).
	MovedFolders int
	// MovedCodes counts codes that moved out of deleted folders.
	MovedCodes int
}

func ruleError(err error) error {
	var r *code.ErrFolderRule
	if errors.As(err, &r) {
		return fmt.Errorf("%s: %w", r.Msg, ErrInvalid)
	}
	return err
}

// dbq is what a pool and a transaction share.
type dbq interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func loadFolderRows(ctx context.Context, q dbq, lock bool) ([]FolderRow, error) {
	sql := `select f.id, f.title, coalesce(f.parent_id, ''), f.sort_order, f.created_at, f.updated_at,
	               (select count(*) from codes c where c.folder_id = f.id)
	          from folders f order by f.sort_order, f.title, f.id`
	if lock {
		// the counting subquery cannot be combined with FOR UPDATE on f alone
		sql = `select f.id, f.title, coalesce(f.parent_id, ''), f.sort_order, f.created_at, f.updated_at, 0
		         from folders f order by f.sort_order, f.title, f.id for update`
	}
	rows, err := q.Query(ctx, sql)
	if err != nil {
		return nil, wrap("list folders", err)
	}
	defer rows.Close()
	out := []FolderRow{}
	for rows.Next() {
		var r FolderRow
		if err := rows.Scan(&r.ID, &r.Title, &r.ParentID, &r.SortOrder, &r.CreatedAt, &r.UpdatedAt, &r.Codes); err != nil {
			return nil, wrap("list folders", err)
		}
		out = append(out, r)
	}
	return out, wrap("list folders", rows.Err())
}

func treeOf(rows []FolderRow) code.Tree {
	fs := make([]code.Folder, len(rows))
	for i, r := range rows {
		fs[i] = r.Folder
	}
	return code.NewTree(fs)
}

// Folders lists every folder of the instance, with direct code counts.
func (s *Store) Folders(ctx context.Context) ([]FolderRow, error) {
	return loadFolderRows(ctx, s.pool, false)
}

// FolderTree is Folders plus the number of codes in no folder.
func (s *Store) FolderTree(ctx context.Context) (FolderTreeView, error) {
	rows, err := loadFolderRows(ctx, s.pool, false)
	if err != nil {
		return FolderTreeView{}, err
	}
	var root int
	if err := s.pool.QueryRow(ctx, `select count(*) from codes where folder_id is null`).Scan(&root); err != nil {
		return FolderTreeView{}, wrap("count unfiled codes", err)
	}
	return FolderTreeView{Folders: rows, RootCodes: root}, nil
}

// Folder reads one.
func (s *Store) Folder(ctx context.Context, id string) (FolderRow, error) {
	rows, err := loadFolderRows(ctx, s.pool, false)
	if err != nil {
		return FolderRow{}, err
	}
	for _, r := range rows {
		if r.ID == id {
			return r, nil
		}
	}
	return FolderRow{}, wrap("read folder", pgx.ErrNoRows)
}

// inTx runs fn with the folder rows locked and the tree loaded.
func (s *Store) inFolderTx(ctx context.Context, fn func(tx pgx.Tx, rows []FolderRow, tree code.Tree) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("folders", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	rows, err := loadFolderRows(ctx, tx, true)
	if err != nil {
		return err
	}
	if err := fn(tx, rows, treeOf(rows)); err != nil {
		return err
	}
	return wrap("folders", tx.Commit(ctx))
}

func newFolderID() (string, error) {
	var b [3]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "f" + hex.EncodeToString(b[:]), nil
}

func nextOrder(tree code.Tree, rows []FolderRow, parent string) int {
	next := 0
	for _, id := range tree.Children(parent) {
		for _, r := range rows {
			if r.ID == id && r.SortOrder >= next {
				next = r.SortOrder + 1
			}
		}
	}
	return next
}

// CreateFolder adds a folder at the end of parent's children ("" = root).
func (s *Store) CreateFolder(ctx context.Context, title, parent string) (FolderRow, error) {
	title, err := code.CleanFolderTitle(title)
	if err != nil {
		return FolderRow{}, fmt.Errorf("%s: %w", err.Error(), ErrInvalid)
	}
	var out FolderRow
	err = s.inFolderTx(ctx, func(tx pgx.Tx, rows []FolderRow, tree code.Tree) error {
		if err := tree.CheckCreate(parent); err != nil {
			return ruleError(err)
		}
		order := nextOrder(tree, rows, parent)
		for try := 0; try < 5; try++ {
			id, err := newFolderID()
			if err != nil {
				return err
			}
			// on conflict do nothing: a random id that is taken inserts no
			// row, so the next try draws another instead of aborting the
			// transaction.
			err = tx.QueryRow(ctx, `
				insert into folders (id, slug, title, parent_id, sort_order)
				values ($1, $1, $2, $3, $4)
				on conflict do nothing
				returning id, title, coalesce(parent_id, ''), sort_order, created_at, updated_at`,
				id, title, nullable(parent), order).
				Scan(&out.ID, &out.Title, &out.ParentID, &out.SortOrder, &out.CreatedAt, &out.UpdatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				if isCheckViolation(err) {
					return fmt.Errorf("%s: %w", checkMessage(err), ErrInvalid)
				}
				return wrap("create folder", err)
			}
			return nil
		}
		return fmt.Errorf("could not pick a free folder id: %w", ErrConflict)
	})
	return out, err
}

// RenameFolder changes a folder's title.
func (s *Store) RenameFolder(ctx context.Context, id, title string) (FolderRow, error) {
	title, err := code.CleanFolderTitle(title)
	if err != nil {
		return FolderRow{}, fmt.Errorf("%s: %w", err.Error(), ErrInvalid)
	}
	var out FolderRow
	err = s.pool.QueryRow(ctx, `
		update folders set title = $2, updated_at = now() where id = $1
		returning id, title, coalesce(parent_id, ''), sort_order, created_at, updated_at`, id, title).
		Scan(&out.ID, &out.Title, &out.ParentID, &out.SortOrder, &out.CreatedAt, &out.UpdatedAt)
	return out, wrap("rename folder", err)
}

// MoveFolder makes id a child of parent ("" = root), last in order. It
// refuses a cycle and a tree deeper than code.MaxFolderDepth.
func (s *Store) MoveFolder(ctx context.Context, id, parent string) (FolderRow, error) {
	var out FolderRow
	err := s.inFolderTx(ctx, func(tx pgx.Tx, rows []FolderRow, tree code.Tree) error {
		cur, ok := tree.Get(id)
		if !ok {
			return wrap("move folder", pgx.ErrNoRows)
		}
		if cur.ParentID == parent {
			for _, r := range rows {
				if r.ID == id {
					out = r
				}
			}
			return nil
		}
		if err := tree.CheckMove(id, parent); err != nil {
			return ruleError(err)
		}
		order := nextOrder(tree, rows, parent)
		err := tx.QueryRow(ctx, `
			update folders set parent_id = $2, sort_order = $3, updated_at = now() where id = $1
			returning id, title, coalesce(parent_id, ''), sort_order, created_at, updated_at`,
			id, nullable(parent), order).
			Scan(&out.ID, &out.Title, &out.ParentID, &out.SortOrder, &out.CreatedAt, &out.UpdatedAt)
		if err != nil {
			if isCheckViolation(err) {
				return fmt.Errorf("%s: %w", checkMessage(err), ErrInvalid)
			}
			return wrap("move folder", err)
		}
		return nil
	})
	return out, err
}

// ReorderFolders sets the order of parent's children. order must list each
// child exactly once.
func (s *Store) ReorderFolders(ctx context.Context, parent string, order []string) error {
	return s.inFolderTx(ctx, func(tx pgx.Tx, rows []FolderRow, tree code.Tree) error {
		if parent != "" {
			if _, ok := tree.Get(parent); !ok {
				return wrap("reorder folders", pgx.ErrNoRows)
			}
		}
		if err := tree.CheckOrder(parent, order); err != nil {
			return ruleError(err)
		}
		return writeOrder(ctx, tx, order)
	})
}

func writeOrder(ctx context.Context, q dbq, order []string) error {
	for i, id := range order {
		if _, err := q.Exec(ctx, `update folders set sort_order = $2, updated_at = now() where id = $1 and sort_order <> $2`, id, i); err != nil {
			return wrap("reorder folders", err)
		}
	}
	return nil
}

// PlaceFolder moves a folder to a 1-based position among its siblings.
func (s *Store) PlaceFolder(ctx context.Context, id string, position int) error {
	return s.inFolderTx(ctx, func(tx pgx.Tx, rows []FolderRow, tree code.Tree) error {
		f, ok := tree.Get(id)
		if !ok {
			return wrap("place folder", pgx.ErrNoRows)
		}
		sibs := append([]string(nil), tree.Children(f.ParentID)...)
		if position < 1 || position > len(sibs) {
			return fmt.Errorf("position must be between 1 and %d: %w", len(sibs), ErrInvalid)
		}
		order := make([]string, 0, len(sibs))
		for _, s := range sibs {
			if s != id {
				order = append(order, s)
			}
		}
		order = append(order[:position-1], append([]string{id}, order[position-1:]...)...)
		return writeOrder(ctx, tx, order)
	})
}

// DeleteFolder deletes a folder. A code is never deleted: in the modes that
// remove a non-empty folder its codes move to the folder's parent.
func (s *Store) DeleteFolder(ctx context.Context, id string, mode code.DeleteMode) (rres DeleteResult, rerr error) {
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "folder.delete", id, string(mode))
		}
	}()
	var res DeleteResult
	err := s.inFolderTx(ctx, func(tx pgx.Tx, rows []FolderRow, tree code.Tree) error {
		f, ok := tree.Get(id)
		if !ok {
			return wrap("delete folder", pgx.ErrNoRows)
		}
		kids := tree.Children(id)
		var own int
		if err := tx.QueryRow(ctx, `select count(*) from codes where folder_id = $1`, id).Scan(&own); err != nil {
			return wrap("delete folder", err)
		}
		switch mode {
		case code.DeleteForbid, "":
			if len(kids) > 0 || own > 0 {
				return ErrFolderNotEmpty
			}
		case code.DeleteToParent:
			// the siblings, then the children, renumbered in one run
			order := []string{}
			for _, sib := range tree.Children(f.ParentID) {
				if sib != id {
					order = append(order, sib)
				}
			}
			order = append(order, kids...)
			if _, err := tx.Exec(ctx, `update folders set parent_id = $2, updated_at = now() where parent_id = $1`, id, nullable(f.ParentID)); err != nil {
				return wrap("delete folder", err)
			}
			if err := writeOrder(ctx, tx, order); err != nil {
				return err
			}
			res.MovedFolders = len(kids)
		case code.DeleteCascade:
		default:
			return fmt.Errorf("unknown delete mode: %w", ErrInvalid)
		}

		doomed := []string{id}
		if mode == code.DeleteCascade {
			doomed = tree.Subtree(id)
		}
		tag, err := tx.Exec(ctx, `update codes set folder_id = $2, updated_at = now() where folder_id = any($1)`, doomed, nullable(f.ParentID))
		if err != nil {
			return wrap("delete folder", err)
		}
		res.MovedCodes = int(tag.RowsAffected())
		tag, err = tx.Exec(ctx, `delete from folders where id = any($1)`, doomed)
		if err != nil {
			return wrap("delete folder", err)
		}
		res.RemovedFolders = int(tag.RowsAffected())

		// close the gap among the siblings that stayed
		if mode == code.DeleteCascade {
			order := []string{}
			for _, sib := range tree.Children(f.ParentID) {
				if sib != id {
					order = append(order, sib)
				}
			}
			return writeOrder(ctx, tx, order)
		}
		return nil
	})
	return res, err
}

// MoveCodes puts the codes in a folder ("" = no folder). It returns how many
// codes moved; a folder that does not exist is ErrNotFound.
func (s *Store) MoveCodes(ctx context.Context, ids []code.ID, folder string) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	strs := make([]string, len(ids))
	for i, id := range ids {
		strs[i] = string(id)
	}
	tag, err := s.pool.Exec(ctx, `update codes set folder_id = $2, updated_at = now() where id = any($1)`, strs, nullable(folder))
	if err != nil {
		return 0, wrap("move codes", err)
	}
	return int(tag.RowsAffected()), nil
}

// FolderCodes lists the codes directly in a folder ("" = in no folder), in the
// order the admin set, newest first among equals.
func (s *Store) FolderCodes(ctx context.Context, folder string) ([]FolderCode, error) {
	rows, err := s.pool.Query(ctx, `
		select c.id, c.slug, c.title, (select count(*) from code_items i where i.code_id = c.id), c.enabled
		  from codes c where c.folder_id is not distinct from $1::text
		 order by c.sort_order, c.created_at desc, c.id limit 500`, nullable(folder))
	if err != nil {
		return nil, wrap("folder codes", err)
	}
	defer rows.Close()
	out := []FolderCode{}
	for rows.Next() {
		var c FolderCode
		if err := rows.Scan(&c.ID, &c.Slug, &c.Title, &c.Items, &c.Enabled); err != nil {
			return nil, wrap("folder codes", err)
		}
		out = append(out, c)
	}
	return out, wrap("folder codes", rows.Err())
}

func isCheckViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23514"
}

func checkMessage(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Message
	}
	return "invalid"
}

// ── what a user may see (UP-04) ────────────────────────────────────────────

// visibleCode is the same test Search applies, plus "has at least one file":
// a code that asks nothing of the person (no channel, no password, no paid
// access, not expired). A user browsing is anonymous to every gate, so only
// such a code may be named; anything else would tell a non-member what is
// behind the lock.
const visibleCode = `not c.named_links_only
	and c.enabled
	and cardinality(c.require_membership) = 0
	and c.password_hash is null
	and c.entitlement is null
	and (c.expires_at is null or c.expires_at > now())
	and exists (select 1 from code_items i where i.code_id = c.id)
	and ` + archiveOpen + `
`

// BrowseCode is a code a user may be shown.
type BrowseCode struct {
	ID    code.ID
	Slug  code.Slug
	Title string
}

// BrowseChild is a subfolder that has something to show.
type BrowseChild struct {
	code.Folder
	// Codes counts the visible codes in it and everything under it.
	Codes int
}

// Browse is one screen of the user's folder browser.
type Browse struct {
	// Folder is nil at the root.
	Folder   *code.Folder
	Path     []code.Folder
	Children []BrowseChild
	Codes    []BrowseCode
	// Total is the number of visible codes directly in this folder.
	Total int
}

// BrowseFolder returns what a user without any gate passed may see in a
// folder ("" = the top). A folder with no visible code anywhere under it is
// reported as ErrNotFound, the same as a folder that does not exist, so its
// existence is not revealed. page is 0-based.
func (s *Store) BrowseFolder(ctx context.Context, folder string, page, size int) (Browse, error) {
	if size <= 0 || size > 50 {
		size = 10
	}
	if page < 0 {
		page = 0
	}
	rows, err := loadFolderRows(ctx, s.pool, false)
	if err != nil {
		return Browse{}, err
	}
	tree := treeOf(rows)

	// visible codes per folder ("" = in no folder), then summed up the tree
	counts := map[string]int{}
	cr, err := s.pool.Query(ctx, `select coalesce(c.folder_id, ''), count(*) from codes c where `+visibleCode+` group by 1`)
	if err != nil {
		return Browse{}, wrap("browse", err)
	}
	for cr.Next() {
		var f string
		var n int
		if err := cr.Scan(&f, &n); err != nil {
			cr.Close()
			return Browse{}, wrap("browse", err)
		}
		counts[f] = n
	}
	cr.Close()
	if err := cr.Err(); err != nil {
		return Browse{}, wrap("browse", err)
	}
	under := map[string]int{}
	for f, n := range counts {
		for _, p := range tree.Path(f) {
			under[p.ID] += n
		}
	}

	out := Browse{Total: counts[folder]}
	if folder != "" {
		f, ok := tree.Get(folder)
		if !ok || under[folder] == 0 {
			return Browse{}, wrap("browse", pgx.ErrNoRows)
		}
		out.Folder = &f
		out.Path = tree.Path(folder)
	}
	for _, id := range tree.Children(folder) {
		if under[id] > 0 {
			f, _ := tree.Get(id)
			out.Children = append(out.Children, BrowseChild{Folder: f, Codes: under[id]})
		}
	}
	cq, err := s.pool.Query(ctx, `
		select c.id, c.slug, c.title from codes c
		 where c.folder_id is not distinct from $1::text and `+visibleCode+`
		 order by c.sort_order, c.created_at desc, c.id
		 limit $2 offset $3`, nullable(folder), size, page*size)
	if err != nil {
		return Browse{}, wrap("browse", err)
	}
	defer cq.Close()
	for cq.Next() {
		var c BrowseCode
		if err := cq.Scan(&c.ID, &c.Slug, &c.Title); err != nil {
			return Browse{}, wrap("browse", err)
		}
		out.Codes = append(out.Codes, c)
	}
	return out, wrap("browse", cq.Err())
}
