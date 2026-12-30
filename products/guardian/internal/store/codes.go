package store

import (
	"context"
	"crypto/rand"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
)

// Code is one guardian code: what the channel link carries, mapped to a code
// (or start parameter) inside a target.
type Code struct {
	ID        int64
	Code      string
	TargetID  int64
	Slug      string
	Title     string
	Entered   int64
	Sent      int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

var (
	codeRE       = regexp.MustCompile(`^[a-z0-9_-]{4,32}$`)
	externalRE   = regexp.MustCompile(`^[A-Za-z0-9_-]{0,64}$`)
	codeAlphabet = "abcdefghjkmnpqrstuvwxyz23456789"
)

// ValidSlugFor checks a destination for a target kind: an uploader code must
// fit a ticket (guardv1.MaxSlug), an external start parameter is free.
func ValidSlugFor(kind, slug string) error {
	if kind == TargetUploader {
		if !guardv1.ValidSlug(slug) {
			return fmt.Errorf("%w: the code must be lower-case letters, digits, - and _, at most %d characters", ErrInvalid, guardv1.MaxSlug)
		}
		return nil
	}
	if !externalRE.MatchString(slug) {
		return fmt.Errorf("%w: start parameter", ErrInvalid)
	}
	return nil
}

// ParseCode normalises a typed guardian code.
func ParseCode(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	return s, codeRE.MatchString(s)
}

func newCode() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
	}
	return string(b)
}

const codeCols = `id, code, target_id, slug, title, entered, sent, created_at, updated_at`

func scanCode(r pgx.Row) (Code, error) {
	var c Code
	err := r.Scan(&c.ID, &c.Code, &c.TargetID, &c.Slug, &c.Title, &c.Entered, &c.Sent, &c.CreatedAt, &c.UpdatedAt)
	return c, err
}

func cleanTitle(t string) string {
	t = strings.TrimSpace(t)
	if r := []rune(t); len(r) > 120 {
		t = string(r[:120])
	}
	return t
}

// AddCode creates a guardian code for slug in target. custom may be empty
// (a random code is made).
func (s *Store) AddCode(ctx context.Context, targetID int64, slug, title, custom string) (Code, error) {
	t, err := s.Target(ctx, targetID)
	if err != nil {
		return Code{}, err
	}
	if err := ValidSlugFor(t.Kind, slug); err != nil {
		return Code{}, err
	}
	title = cleanTitle(title)
	if custom != "" {
		cc, ok := ParseCode(custom)
		if !ok {
			return Code{}, fmt.Errorf("%w: code", ErrInvalid)
		}
		c, err := scanCode(s.pool.QueryRow(ctx, `insert into codes (code, target_id, slug, title) values ($1,$2,$3,$4) returning `+codeCols, cc, targetID, slug, title))
		return c, wrap("add code", err)
	}
	for i := 0; i < 6; i++ {
		c, err := scanCode(s.pool.QueryRow(ctx, `insert into codes (code, target_id, slug, title) values ($1,$2,$3,$4) returning `+codeCols, newCode(), targetID, slug, title))
		if err == nil {
			return c, nil
		}
		if wrapped := wrap("add code", err); !isConflict(wrapped) {
			return Code{}, wrapped
		}
	}
	return Code{}, fmt.Errorf("%w: could not make a free code", ErrConflict)
}

func isConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), ErrConflict.Error())
}

// BulkItem is one destination for AddCodes.
type BulkItem struct{ Slug, Title string }

// AddCodes makes a guardian code for each item. An item that already has a
// guardian code in this target keeps it (Created false for it).
func (s *Store) AddCodes(ctx context.Context, targetID int64, items []BulkItem) (out []Code, created []bool, err error) {
	if len(items) == 0 || len(items) > 200 {
		return nil, nil, fmt.Errorf("%w: between 1 and 200 codes at a time", ErrInvalid)
	}
	for _, it := range items {
		c, err := scanCode(s.pool.QueryRow(ctx, `select `+codeCols+` from codes where target_id = $1 and slug = $2 order by id limit 1`, targetID, it.Slug))
		if err == nil {
			out, created = append(out, c), append(created, false)
			continue
		}
		c, err = s.AddCode(ctx, targetID, it.Slug, it.Title, "")
		if err != nil {
			return out, created, err
		}
		out, created = append(out, c), append(created, true)
	}
	return out, created, nil
}

// CodeFilter narrows ListCodes. Q matches the guardian code, the destination
// or the title (case-insensitive substring, LIKE characters escaped).
type CodeFilter struct {
	TargetID int64
	Q        string
	Limit    int
	Offset   int
}

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ListCodes pages codes, newest first, with the total.
func (s *Store) ListCodes(ctx context.Context, f CodeFilter) ([]Code, int, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	pat := "%" + likeEscape(strings.ToLower(strings.TrimSpace(f.Q))) + "%"
	where := `($1::bigint = 0 or target_id = $1) and (lower(code) like $2 or lower(slug) like $2 or lower(title) like $2)`
	var total int
	if err := s.pool.QueryRow(ctx, `select count(*) from codes where `+where, f.TargetID, pat).Scan(&total); err != nil {
		return nil, 0, wrap("count codes", err)
	}
	rows, err := s.pool.Query(ctx, `select `+codeCols+` from codes where `+where+` order by id desc limit $3 offset $4`, f.TargetID, pat, f.Limit, f.Offset)
	if err != nil {
		return nil, 0, wrap("list codes", err)
	}
	defer rows.Close()
	var out []Code
	for rows.Next() {
		c, err := scanCode(rows)
		if err != nil {
			return nil, 0, wrap("list codes", err)
		}
		out = append(out, c)
	}
	return out, total, wrap("list codes", rows.Err())
}

// CodeByID looks one up.
func (s *Store) CodeByID(ctx context.Context, id int64) (Code, error) {
	c, err := scanCode(s.pool.QueryRow(ctx, `select `+codeCols+` from codes where id = $1`, id))
	return c, wrap("code", err)
}

// Resolve finds the guardian code a user opened, with its target.
func (s *Store) Resolve(ctx context.Context, code string) (Code, Target, error) {
	cc, ok := ParseCode(code)
	if !ok {
		return Code{}, Target{}, fmt.Errorf("store: resolve: %w", ErrNotFound)
	}
	c, err := s.codeBy(ctx, `where code = $1`, cc)
	if err != nil {
		return Code{}, Target{}, err
	}
	t, err := s.Target(ctx, c.TargetID)
	return c, t, err
}

func (s *Store) codeBy(ctx context.Context, where string, arg any) (Code, error) {
	c, err := scanCode(s.pool.QueryRow(ctx, `select `+codeCols+` from codes `+where, arg))
	return c, wrap("code", err)
}

// CodePatch changes a code; nil leaves a field alone. Changing TargetID or
// Slug re-points the link without changing it (K3).
type CodePatch struct {
	TargetID *int64
	Slug     *string
	Title    *string
}

// PatchCode updates a code, checking the destination against its (new) target.
func (s *Store) PatchCode(ctx context.Context, id int64, p CodePatch) (Code, error) {
	cur, err := s.CodeByID(ctx, id)
	if err != nil {
		return Code{}, err
	}
	tid, slug, title := cur.TargetID, cur.Slug, cur.Title
	if p.TargetID != nil {
		tid = *p.TargetID
	}
	if p.Slug != nil {
		slug = *p.Slug
	}
	if p.Title != nil {
		title = cleanTitle(*p.Title)
	}
	t, err := s.Target(ctx, tid)
	if err != nil {
		return Code{}, err
	}
	if err := ValidSlugFor(t.Kind, slug); err != nil {
		return Code{}, err
	}
	c, err := scanCode(s.pool.QueryRow(ctx, `update codes set target_id=$2, slug=$3, title=$4, updated_at=now() where id=$1 returning `+codeCols, id, tid, slug, title))
	return c, wrap("patch code", err)
}

// DeleteCode removes a code (its channel links stop working).
func (s *Store) DeleteCode(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `delete from codes where id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return wrap("delete code", err)
}

// Hit counts on the code row: entered (link opened) or sent (ticket given).
func (s *Store) Hit(ctx context.Context, id int64, sent bool) error {
	q := `update codes set entered = entered + 1 where id = $1`
	if sent {
		q = `update codes set sent = sent + 1 where id = $1`
	}
	_, err := s.pool.Exec(ctx, q, id)
	return wrap("hit", err)
}
