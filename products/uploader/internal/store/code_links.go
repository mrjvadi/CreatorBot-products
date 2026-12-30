package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
)

// The named links of a code (0026). The limit of people is enforced here under
// a row lock on the link, like a code's total cap (global_cap.go).

// Why a place on a link cannot be taken.
var (
	ErrLinkOff     = errors.New("store: this link is switched off or gone")
	ErrLinkExpired = errors.New("store: this link has expired")
	ErrLinkFull    = errors.New("store: this link has reached its limit of people")
)

const linkColumns = `id, code_id, payload, name, active, expires_at, coalesce(max_people, 0), created_by, created_at`

func scanCodeLink(row pgx.Row) (codelink.Link, error) {
	var l codelink.Link
	var codeID string
	var expires *time.Time
	err := row.Scan(&l.ID, &codeID, &l.Payload, &l.Name, &l.Active, &expires, &l.MaxPeople, &l.CreatedBy, &l.CreatedAt)
	l.CodeID = code.ID(codeID)
	if expires != nil {
		l.ExpiresAt = *expires
	}
	return l, err
}

// CreateLink adds a link with a fresh random payload.
func (s *Store) CreateLink(ctx context.Context, l codelink.Link) (codelink.Link, error) {
	l.Name = strings.TrimSpace(l.Name)
	if err := l.Validate(); err != nil {
		return codelink.Link{}, fmt.Errorf("%s: %w", err, ErrInvalid)
	}
	payload, err := codelink.NewPayload()
	if err != nil {
		return codelink.Link{}, wrap("create link", err)
	}
	out, err := scanCodeLink(s.pool.QueryRow(ctx, `
		insert into code_links (code_id, payload, name, expires_at, max_people, created_by)
		select $1, $2, $3, $4, nullif($5, 0), $6
		 where not exists (select 1 from codes where slug = $2) and not exists (select 1 from folders where slug = $2)
		returning `+linkColumns, string(l.CodeID), payload, l.Name, nullTime(l.ExpiresAt), l.MaxPeople, l.CreatedBy))
	if errors.Is(err, pgx.ErrNoRows) {
		return codelink.Link{}, fmt.Errorf("store: create link: %w", ErrConflict)
	}
	if err != nil {
		return codelink.Link{}, wrap("create link", err)
	}
	s.auditCtx(ctx, 0, "link.create", s.slugOf(ctx, l.CodeID), l.Name)
	return out, nil
}

// LinkByPayload finds the link a start payload names.
func (s *Store) LinkByPayload(ctx context.Context, payload string) (codelink.Link, error) {
	if !codelink.ValidPayload(payload) {
		return codelink.Link{}, ErrNotFound
	}
	l, err := scanCodeLink(s.pool.QueryRow(ctx, `select `+linkColumns+` from code_links where payload = $1`, payload))
	if err != nil {
		return codelink.Link{}, wrap("read link", err)
	}
	return l, nil
}

// Link reads one link of a code.
func (s *Store) Link(ctx context.Context, id int64) (codelink.Link, error) {
	l, err := scanCodeLink(s.pool.QueryRow(ctx, `select `+linkColumns+` from code_links where id = $1`, id))
	if err != nil {
		return codelink.Link{}, wrap("read link", err)
	}
	return l, nil
}

// CodeLinks lists a code's links, oldest first.
func (s *Store) CodeLinks(ctx context.Context, id code.ID) ([]codelink.Link, error) {
	rows, err := s.pool.Query(ctx, `select `+linkColumns+` from code_links where code_id = $1 order by id`, string(id))
	if err != nil {
		return nil, wrap("list links", err)
	}
	defer rows.Close()
	out := []codelink.Link{}
	for rows.Next() {
		l, err := scanCodeLink(rows)
		if err != nil {
			return nil, wrap("list links", err)
		}
		out = append(out, l)
	}
	return out, wrap("list links", rows.Err())
}

// LinkStats is, per link of a code, what it did.
func (s *Store) LinkStats(ctx context.Context, id code.ID) (map[int64]codelink.Stats, error) {
	rows, err := s.pool.Query(ctx, `
		select p.link_id, count(*), count(p.received_at), coalesce(sum(p.downloads), 0), count(p.claimed_at)
		  from code_link_people p join code_links l on l.instance_id = p.instance_id and l.id = p.link_id
		 where l.code_id = $1 group by p.link_id`, string(id))
	if err != nil {
		return nil, wrap("link stats", err)
	}
	defer rows.Close()
	out := map[int64]codelink.Stats{}
	for rows.Next() {
		var link int64
		var st codelink.Stats
		if err := rows.Scan(&link, &st.Opened, &st.Received, &st.Downloads, &st.Taken); err != nil {
			return nil, wrap("link stats", err)
		}
		out[link] = st
	}
	return out, wrap("link stats", rows.Err())
}

// LinkPatch is a partial change of a link; a nil field is left alone.
type LinkPatch struct {
	Name      *string
	Active    *bool
	ExpiresAt *time.Time // the zero time removes the expiry
	MaxPeople *int       // 0 removes the limit
}

// PatchLink changes a link of the given code.
func (s *Store) PatchLink(ctx context.Context, codeID code.ID, id int64, p LinkPatch) (codelink.Link, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return codelink.Link{}, wrap("patch link", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	l, err := scanCodeLink(tx.QueryRow(ctx, `select `+linkColumns+` from code_links where id = $1 and code_id = $2 for update`, id, string(codeID)))
	if err != nil {
		return codelink.Link{}, wrap("patch link", err)
	}
	if p.Name != nil {
		l.Name = strings.TrimSpace(*p.Name)
	}
	if p.Active != nil {
		l.Active = *p.Active
	}
	if p.ExpiresAt != nil {
		l.ExpiresAt = *p.ExpiresAt
	}
	if p.MaxPeople != nil {
		l.MaxPeople = *p.MaxPeople
	}
	if err := l.Validate(); err != nil {
		return codelink.Link{}, fmt.Errorf("%s: %w", err, ErrInvalid)
	}
	if _, err := tx.Exec(ctx, `update code_links set name = $2, active = $3, expires_at = $4, max_people = nullif($5, 0) where id = $1`,
		id, l.Name, l.Active, nullTime(l.ExpiresAt), l.MaxPeople); err != nil {
		return codelink.Link{}, wrap("patch link", err)
	}
	return l, wrap("patch link", tx.Commit(ctx))
}

// DeleteLink removes a link of the given code, with its counts.
func (s *Store) DeleteLink(ctx context.Context, codeID code.ID, id int64) error {
	tag, err := s.pool.Exec(ctx, `delete from code_links where id = $1 and code_id = $2`, id, string(codeID))
	if err != nil {
		return wrap("delete link", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	s.auditCtx(ctx, 0, "link.delete", s.slugOf(ctx, codeID), "")
	return nil
}

// NamedLinksOnly says whether a code's own link is closed.
func (s *Store) NamedLinksOnly(ctx context.Context, id code.ID) (bool, error) {
	var only bool
	err := s.pool.QueryRow(ctx, `select named_links_only from codes where id = $1`, string(id)).Scan(&only)
	return only, wrap("read code", err)
}

// SetNamedLinksOnly closes or reopens a code's own link.
func (s *Store) SetNamedLinksOnly(ctx context.Context, id code.ID, only bool) error {
	tag, err := s.pool.Exec(ctx, `update codes set named_links_only = $2 where id = $1`, string(id), only)
	if err != nil {
		return wrap("save code", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	s.auditCtx(ctx, 0, "code.named_only", s.slugOf(ctx, id), fmt.Sprint(only))
	return nil
}

// LinkPeople is how many places are taken and whether this person holds one.
func (s *Store) LinkPeople(ctx context.Context, link, user int64) (taken int, holds bool, err error) {
	err = s.pool.QueryRow(ctx, `select count(*) filter (where claimed_at is not null),
		       coalesce(bool_or(telegram_id = $2 and claimed_at is not null), false)
		  from code_link_people where link_id = $1`, link, user).Scan(&taken, &holds)
	return taken, holds, wrap("count link people", err)
}

// OpenLink records that a person opened a link.
func (s *Store) OpenLink(ctx context.Context, link, user int64, at time.Time) error {
	_, err := s.pool.Exec(ctx, `insert into code_link_people (link_id, telegram_id, opened_at) values ($1, $2, $3)
		on conflict (instance_id, link_id, telegram_id) do nothing`, link, user, at)
	return wrap("open link", err)
}

// ClaimLinkPlace takes one of the link's places for the person, or says why it
// cannot. The link row is locked, so two people racing for the last place are
// serialised; a person who already holds a place keeps it and is not counted
// again. The link's switch and expiry are read under the same lock, so a link
// revoked a moment ago does not deliver.
func (s *Store) ClaimLinkPlace(ctx context.Context, link, user int64, now time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("claim link", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	l, err := scanCodeLink(tx.QueryRow(ctx, `select `+linkColumns+` from code_links where id = $1 for update`, link))
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrLinkOff
	}
	if err != nil {
		return wrap("claim link", err)
	}
	var taken int
	var holds bool
	if err := tx.QueryRow(ctx, `select count(*) filter (where claimed_at is not null),
		       coalesce(bool_or(telegram_id = $2 and claimed_at is not null), false)
		  from code_link_people where link_id = $1`, link, user).Scan(&taken, &holds); err != nil {
		return wrap("claim link", err)
	}
	switch l.StateFor(now, taken, holds) {
	case codelink.Off:
		return ErrLinkOff
	case codelink.Expired:
		return ErrLinkExpired
	case codelink.Full:
		return ErrLinkFull
	case codelink.OK:
	}
	if _, err := tx.Exec(ctx, `insert into code_link_people (link_id, telegram_id, opened_at, claimed_at) values ($1, $2, $3, $3)
		on conflict (instance_id, link_id, telegram_id) do update
		   set claimed_at = coalesce(code_link_people.claimed_at, excluded.claimed_at)`, link, user, now); err != nil {
		return wrap("claim link", err)
	}
	return wrap("claim link", tx.Commit(ctx))
}

// ReleaseLinkPlace gives back a place nothing was delivered for.
func (s *Store) ReleaseLinkPlace(ctx context.Context, link, user int64) error {
	_, err := s.pool.Exec(ctx, `update code_link_people set claimed_at = null
		 where link_id = $1 and telegram_id = $2 and received_at is null`, link, user)
	return wrap("release link", err)
}

// RecordLinkDelivery counts files that reached a person through a link and
// marks the delivery row (0: there is none) as having come through it.
func (s *Store) RecordLinkDelivery(ctx context.Context, link, user, delivery int64, at time.Time) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("record link delivery", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `update code_link_people
		   set received_at = coalesce(received_at, $3), claimed_at = coalesce(claimed_at, $3), downloads = downloads + 1
		 where link_id = $1 and telegram_id = $2`, link, user, at); err != nil {
		return wrap("record link delivery", err)
	}
	if delivery != 0 {
		if _, err := tx.Exec(ctx, `update deliveries set link_id = $2 where id = $1`, delivery, link); err != nil {
			return wrap("record link delivery", err)
		}
	}
	return wrap("record link delivery", tx.Commit(ctx))
}

// DeliveryLink says which link a delivery came through: viaLink is true when
// it came through one, and payload is "" when that link is gone.
func (s *Store) DeliveryLink(ctx context.Context, delivery int64) (payload string, viaLink bool, err error) {
	err = s.pool.QueryRow(ctx, `select coalesce(l.payload, ''), d.link_id is not null
		  from deliveries d left join code_links l on l.instance_id = d.instance_id and l.id = d.link_id
		 where d.id = $1`, delivery).Scan(&payload, &viaLink)
	return payload, viaLink, wrap("read delivery link", err)
}
