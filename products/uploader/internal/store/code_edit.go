package store

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/code"
)

// Code authoring (Lane A): editing the items of a code one at a time, a
// random free slug, a keyset-paged search for the panel, and the per-code
// delivery numbers.
//
// SaveCode replaces a code's items wholesale, which is right for "save the
// whole editor" and wrong for "the admin sent one more file while someone
// else reordered": the second would silently undo the first. These methods
// each lock the code's row, change only what they were asked to, and leave
// every other item exactly as it was (file ids, fingerprints, covers, storage
// copies, caption entities all survive a reorder).

// MaxCaption is Telegram's caption limit.
const MaxCaption = 1024

// shiftBase moves positions out of the way while they are renumbered. The
// primary key is (instance, code, position) and not deferrable, so two rows
// cannot swap places in one UPDATE without a detour.
const shiftBase = 1_000_000

// lockCode takes the row lock that serialises every item edit of one code. A
// code that is not this instance's is ErrNotFound, as everywhere.
func lockCode(ctx context.Context, tx pgx.Tx, id code.ID) error {
	var one int
	return wrap("lock code", tx.QueryRow(ctx, `select 1 from codes where id = $1 for update`, string(id)).Scan(&one))
}

func touchCode(ctx context.Context, tx pgx.Tx, id code.ID) error {
	_, err := tx.Exec(ctx, `update codes set updated_at = now() where id = $1`, string(id))
	return wrap("touch code", err)
}

func insertItem(ctx context.Context, tx pgx.Tx, id code.ID, it code.Item) error {
	entities, err := json.Marshal(nonNilEntities(it.CaptionEntities))
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertItemSQL, append([]any{string(id), it.Position}, itemArgs(it, string(entities))...)...)
	return err
}

// AddItem appends an item at the end of the code and returns its position.
// The position is decided under the row lock, so two files arriving together
// (an album) get two different positions instead of one of them failing.
func (s *Store) AddItem(ctx context.Context, id code.ID, it code.Item) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, wrap("add item", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockCode(ctx, tx, id); err != nil {
		return 0, err
	}
	var next int
	if err := tx.QueryRow(ctx, `select coalesce(max(position) + 1, 0) from code_items where code_id = $1`, string(id)).Scan(&next); err != nil {
		return 0, wrap("add item", err)
	}
	it.Position = next
	if err := it.Validate(); err != nil {
		return 0, fmt.Errorf("store: add item: %s: %w", err.Error(), ErrInvalid)
	}
	if err := insertItem(ctx, tx, id, it); err != nil {
		return 0, wrap("add item", err)
	}
	if err := touchCode(ctx, tx, id); err != nil {
		return 0, err
	}
	return next, wrap("add item", tx.Commit(ctx))
}

// renumber rewrites positions: oldPositions[i] becomes i. Rows not listed
// must not exist (the caller passes every position it wants to keep).
func renumber(ctx context.Context, tx pgx.Tx, id code.ID, oldPositions []int) error {
	if _, err := tx.Exec(ctx, `update code_items set position = position + $2 where code_id = $1`, string(id), shiftBase); err != nil {
		return err
	}
	newPos := make([]int, len(oldPositions))
	for i := range newPos {
		newPos[i] = i
	}
	_, err := tx.Exec(ctx, `
		update code_items i set position = m.new_pos
		  from unnest($2::int[], $3::int[]) as m(old_pos, new_pos)
		 where i.code_id = $1 and i.position = m.old_pos + $4`,
		string(id), oldPositions, newPos, shiftBase)
	return err
}

func positionsOf(ctx context.Context, tx pgx.Tx, id code.ID) ([]int, error) {
	rows, err := tx.Query(ctx, `select position from code_items where code_id = $1 order by position`, string(id))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var p int
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RemoveItem deletes the item at position and closes the gap, so positions
// stay 0..n-1.
func (s *Store) RemoveItem(ctx context.Context, id code.ID, position int) (rerr error) {
	slug := s.slugOf(ctx, id)
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "code.item.remove", slug, "file "+itoa(int64(position)+1))
		}
	}()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("remove item", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockCode(ctx, tx, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `delete from code_items where code_id = $1 and position = $2`, string(id), position)
	if err != nil {
		return wrap("remove item", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("remove item", pgx.ErrNoRows)
	}
	rest, err := positionsOf(ctx, tx, id)
	if err != nil {
		return wrap("remove item", err)
	}
	if err := renumber(ctx, tx, id, rest); err != nil {
		return wrap("remove item", err)
	}
	if err := touchCode(ctx, tx, id); err != nil {
		return err
	}
	return wrap("remove item", tx.Commit(ctx))
}

// ReorderItems puts the items in a new order. order lists the CURRENT
// positions in the order they should have afterwards, so [2,0,1] makes the
// third item first. It must be a permutation of 0..n-1; anything else
// (a stale panel that does not know about a file added meanwhile) is
// ErrInvalid and changes nothing.
func (s *Store) ReorderItems(ctx context.Context, id code.ID, order []int) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("reorder items", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockCode(ctx, tx, id); err != nil {
		return err
	}
	have, err := positionsOf(ctx, tx, id)
	if err != nil {
		return wrap("reorder items", err)
	}
	if len(order) != len(have) {
		return fmt.Errorf("store: reorder items: the code has %d files, the new order lists %d: %w", len(have), len(order), ErrInvalid)
	}
	seen := make(map[int]bool, len(order))
	for _, p := range order {
		if p < 0 || p >= len(have) || seen[p] {
			return fmt.Errorf("store: reorder items: not a permutation of the current positions: %w", ErrInvalid)
		}
		seen[p] = true
	}
	if err := renumber(ctx, tx, id, order); err != nil {
		return wrap("reorder items", err)
	}
	if err := touchCode(ctx, tx, id); err != nil {
		return err
	}
	return wrap("reorder items", tx.Commit(ctx))
}

// MoveItem moves one item from a position to another, shifting those between.
func (s *Store) MoveItem(ctx context.Context, id code.ID, from, to int) (rerr error) {
	slug := s.slugOf(ctx, id)
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "code.item.move", slug, itoa(int64(from)+1)+" -> "+itoa(int64(to)+1))
		}
	}()
	c, err := s.Code(ctx, id)
	if err != nil {
		return err
	}
	n := len(c.Items)
	if from < 0 || from >= n || to < 0 || to >= n {
		return fmt.Errorf("store: move item: positions must be between 1 and %d: %w", n, ErrInvalid)
	}
	order := make([]int, 0, n)
	for i := 0; i < n; i++ {
		if i != from {
			order = append(order, i)
		}
	}
	order = append(order[:to], append([]int{from}, order[to:]...)...)
	return s.ReorderItems(ctx, id, order)
}

// SetItemCaption replaces one item's caption. The old caption's formatting
// described the old text, so it is dropped with it. An empty caption clears.
func (s *Store) SetItemCaption(ctx context.Context, id code.ID, position int, caption string) (rerr error) {
	slug := s.slugOf(ctx, id)
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "code.item.caption", slug, "file "+itoa(int64(position)+1))
		}
	}()
	caption = strings.TrimSpace(caption)
	if n := len([]rune(caption)); n > MaxCaption {
		return fmt.Errorf("store: set caption: a caption holds at most %d characters, this has %d: %w", MaxCaption, n, ErrInvalid)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("set caption", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := lockCode(ctx, tx, id); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `
		update code_items set caption = $3, caption_entities = '[]'::jsonb
		 where code_id = $1 and position = $2`, string(id), position, caption)
	if err != nil {
		return wrap("set caption", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("set caption", pgx.ErrNoRows)
	}
	if err := touchCode(ctx, tx, id); err != nil {
		return err
	}
	return wrap("set caption", tx.Commit(ctx))
}

// ── random slugs ───────────────────────────────────────────────────────────

// slugAlphabet leaves out what is misread aloud or on a phone (0/o, 1/l/i).
const slugAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"

// SlugLength is the random part of a generated slug.
const SlugLength = 8

// randomSlug is replaced in tests that need a collision on purpose.
var randomSlug = func(prefix string) string {
	b := make([]byte, SlugLength)
	if _, err := rand.Read(b); err != nil {
		panic(err) // the system has no randomness; nothing here can proceed
	}
	for i := range b {
		b[i] = slugAlphabet[int(b[i])%len(slugAlphabet)]
	}
	return prefix + string(b)
}

// NextFreeSlug returns a random slug (prefix then 8 characters) that no code
// of this instance uses right now. "Right now": between this and the SaveCode
// another writer could take it, which SaveCode reports as ErrConflict and the
// caller answers by asking again.
func (s *Store) NextFreeSlug(ctx context.Context, prefix string) (code.Slug, error) {
	prefix = strings.ToLower(strings.TrimSpace(prefix))
	if len(prefix)+SlugLength > 64 {
		return "", fmt.Errorf("store: slug prefix %q is too long: %w", prefix, ErrInvalid)
	}
	if code.Slug(prefix).Reserved() {
		return "", fmt.Errorf("store: slug prefix %q: %w: %w", prefix, code.ErrReservedSlug, ErrInvalid)
	}
	for try := 0; try < 12; try++ {
		cand := randomSlug(prefix)
		slug, err := code.ParseSlug(cand)
		if err != nil || string(slug) != cand {
			return "", fmt.Errorf("store: slug prefix %q does not make a valid slug: %w", prefix, ErrInvalid)
		}
		var taken bool
		if err := s.pool.QueryRow(ctx, `select exists(select 1 from codes where slug = $1)`, cand).Scan(&taken); err != nil {
			return "", wrap("next free slug", err)
		}
		if !taken {
			return slug, nil
		}
	}
	return "", fmt.Errorf("store: next free slug: no free slug after 12 tries: %w", ErrConflict)
}

// ── paged search ───────────────────────────────────────────────────────────

// CodesPageResult is one page of the panel's code list.
type CodesPageResult struct {
	Codes []code.Code
	// Next is the cursor for the page after this one; "" on the last page.
	Next string
	// Total is how many codes match the query, whatever the page.
	Total int
}

func encodeCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(t.UnixMicro(), 10) + "|" + id))
}

func decodeCursor(cur string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(cur)
	if err != nil {
		return time.Time{}, "", fmt.Errorf("store: bad page cursor: %w", ErrInvalid)
	}
	us, id, ok := strings.Cut(string(raw), "|")
	n, perr := strconv.ParseInt(us, 10, 64)
	if !ok || perr != nil || id == "" {
		return time.Time{}, "", fmt.Errorf("store: bad page cursor: %w", ErrInvalid)
	}
	return time.UnixMicro(n).UTC(), id, nil
}

// CodesPage lists codes newest first, filtered by text in the slug or title,
// one keyset page at a time. Unlike Codes it has no ceiling: the cursor walks
// every code however many there are, and a search reaches the old ones.
//
// Keyset rather than OFFSET because the list changes while someone pages
// through it: a code created meanwhile shifts every OFFSET page by one (a row
// shown twice), where a cursor continues from exactly where it left off.
//
// The query is data, never a pattern (the same escaping as Search).
func (s *Store) CodesPage(ctx context.Context, query, after string, limit int) (CodesPageResult, error) {
	switch {
	case limit <= 0:
		limit = 30
	case limit > 100:
		limit = 100
	}
	query = strings.TrimSpace(query)
	like := "%" + escapeLike(strings.ToLower(query)) + "%"

	var out CodesPageResult
	if err := s.pool.QueryRow(ctx, `
		select count(*) from codes
		 where ($1 = '' or title ilike $2 escape '\' or slug like $2 escape '\')`, query, like).Scan(&out.Total); err != nil {
		return out, wrap("list codes", err)
	}

	var (
		afterTime any
		afterID   any
	)
	if after != "" {
		t, id, err := decodeCursor(after)
		if err != nil {
			return out, err
		}
		afterTime, afterID = t, id
	}
	rows, err := s.pool.Query(ctx, `
		select `+codeColumns+`, (select count(*) from code_items i where i.code_id = codes.id)
		  from codes
		 where ($1 = '' or title ilike $2 escape '\' or slug like $2 escape '\')
		   and ($3::timestamptz is null or (created_at, id) < ($3::timestamptz, $4::text))
		 order by created_at desc, id desc
		 limit $5`, query, like, afterTime, afterID, limit+1)
	if err != nil {
		return out, wrap("list codes", err)
	}
	defer rows.Close()
	for rows.Next() {
		var items int
		c, err := scanCode(rows, &items)
		if err != nil {
			return out, wrap("list codes", err)
		}
		c.Items = make([]code.Item, items)
		out.Codes = append(out.Codes, c)
	}
	if err := rows.Err(); err != nil {
		return out, wrap("list codes", err)
	}
	if len(out.Codes) > limit {
		out.Codes = out.Codes[:limit]
		last := out.Codes[limit-1]
		out.Next = encodeCursor(last.CreatedAt, string(last.ID))
	}
	return out, nil
}

// ── per-code numbers ───────────────────────────────────────────────────────

// CodeDeliveries is how one code has been received: real counts from the
// deliveries table, nothing estimated.
type CodeDeliveries struct {
	Total       int
	UniqueUsers int
	Last24h     int
	Last7d      int
	Last30d     int
	// Daily is one row per day for the last N days, oldest first, zeros kept.
	Daily []DayCount
	// FirstAt and LastAt are the first and latest delivery; zero when none.
	FirstAt time.Time
	LastAt  time.Time
}

// DeliveriesForCode counts the deliveries of one code and a daily series over
// the last days (1..90).
func (s *Store) DeliveriesForCode(ctx context.Context, id code.ID, days int) (CodeDeliveries, error) {
	if days <= 0 || days > 90 {
		days = 14
	}
	var out CodeDeliveries
	var first, last *time.Time
	err := s.pool.QueryRow(ctx, `
		select count(*),
		       count(distinct telegram_id),
		       count(*) filter (where delivered_at > now() - interval '24 hours'),
		       count(*) filter (where delivered_at > now() - interval '7 days'),
		       count(*) filter (where delivered_at > now() - interval '30 days'),
		       min(delivered_at), max(delivered_at)
		  from deliveries where code_id = $1`, string(id)).
		Scan(&out.Total, &out.UniqueUsers, &out.Last24h, &out.Last7d, &out.Last30d, &first, &last)
	if err != nil {
		return out, wrap("code deliveries", err)
	}
	out.FirstAt, out.LastAt = timeOrZero(first), timeOrZero(last)

	rows, err := s.pool.Query(ctx, `
		with days as (
			select generate_series(date_trunc('day', now()) - ($2 - 1) * interval '1 day',
			                       date_trunc('day', now()), interval '1 day') as day)
		select days.day, count(d.id)
		  from days
		  left join deliveries d on d.code_id = $1 and date_trunc('day', d.delivered_at) = days.day
		 group by days.day order by days.day`, string(id), days)
	if err != nil {
		return out, wrap("code deliveries", err)
	}
	defer rows.Close()
	out.Daily = []DayCount{}
	for rows.Next() {
		var c DayCount
		if err := rows.Scan(&c.Day, &c.Count); err != nil {
			return out, wrap("code deliveries", err)
		}
		out.Daily = append(out.Daily, c)
	}
	return out, wrap("code deliveries", rows.Err())
}

// RenameCode gives a code a new slug (G-4). Every link and every user who
// knows the old slug stops reaching it; nothing else about the code changes.
// The new slug being taken is ErrConflict.
func (s *Store) RenameCode(ctx context.Context, id code.ID, to code.Slug) (rerr error) {
	slug := s.slugOf(ctx, id)
	defer func() {
		if rerr == nil {
			s.auditCtx(ctx, 0, "code.rename", slug, "to "+string(to))
		}
	}()
	norm, err := code.ParseSlug(string(to))
	if err != nil || norm != to {
		return fmt.Errorf("store: rename code: %q is not a valid code: %w", to, ErrInvalid)
	}
	if to.Reserved() {
		return fmt.Errorf("store: rename code: %w: %w", code.ErrReservedSlug, ErrInvalid)
	}
	tag, err := s.pool.Exec(ctx, `update codes set slug = $2 where id = $1`, string(id), string(to))
	if err != nil {
		return wrap("rename code", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("rename code", pgx.ErrNoRows)
	}
	return nil
}
