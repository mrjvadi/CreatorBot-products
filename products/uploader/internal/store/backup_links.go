package store

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/uploader/internal/backup"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/codelink"
)

// Named links and the join-request switch in a backup.

// backupLinks fills the links and the own-link option of one page of codes.
func backupLinks(ctx context.Context, tx pgx.Tx, codes []backup.Code, index map[string]int, ids []string) error {
	rows, err := tx.Query(ctx, `select id, named_links_only from codes where id = any($1)`, ids)
	if err != nil {
		return wrap("backup links", err)
	}
	var id string
	var only bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &only}, func() error {
		v := only
		codes[index[id]].NamedOnly = &v
		return nil
	}); err != nil {
		return wrap("backup links", err)
	}
	rows, err = tx.Query(ctx, `select `+linkColumns+` from code_links where code_id = any($1) order by id`, ids)
	if err != nil {
		return wrap("backup links", err)
	}
	defer rows.Close()
	for rows.Next() {
		l, err := scanCodeLink(rows)
		if err != nil {
			return wrap("backup links", err)
		}
		bl := backup.CodeLink{Payload: l.Payload, Name: l.Name, Active: l.Active, MaxPeople: l.MaxPeople}
		if !l.ExpiresAt.IsZero() {
			t := l.ExpiresAt
			bl.ExpiresAt = &t
		}
		i := index[string(l.CodeID)]
		codes[i].Links = append(codes[i].Links, bl)
	}
	return wrap("backup links", rows.Err())
}

// links restores a restored code's option and links. A link keeps its payload,
// so links already shared work again; one whose payload is taken, or is not a
// payload's shape, is reported and left out.
func (r *restorer) links(ctx context.Context, bc backup.Code, c code.Code) error {
	if bc.NamedOnly != nil {
		if _, err := r.tx.Exec(ctx, `update codes set named_links_only = $2 where id = $1`, string(c.ID), *bc.NamedOnly); err != nil {
			return wrap("restore code", err)
		}
	}
	for _, l := range bc.Links {
		name := strings.TrimSpace(l.Name)
		if !codelink.ValidPayload(l.Payload) || name == "" || utf8.RuneCountInString(name) > codelink.MaxName || l.MaxPeople < 0 {
			r.res.problem("code", string(c.Slug), "one of its links is not valid and was left out")
			continue
		}
		var expires time.Time
		if l.ExpiresAt != nil {
			expires = *l.ExpiresAt
		}
		var restored bool
		err := r.try(ctx, func(tx pgx.Tx) error {
			// A payload that is already this code's link is updated; one
			// that names anything else is left alone.
			tag, err := tx.Exec(ctx, `
				insert into code_links (code_id, payload, name, active, expires_at, max_people, created_by)
				select $1, $2, $3, $4, $5, nullif($6, 0), $7
				 where not exists (select 1 from codes where slug = $2) and not exists (select 1 from folders where slug = $2)
				on conflict (instance_id, payload) do update
				   set name = excluded.name, active = excluded.active, expires_at = excluded.expires_at, max_people = excluded.max_people
				 where code_links.code_id = excluded.code_id`,
				string(c.ID), l.Payload, name, l.Active, nullTime(expires), l.MaxPeople, r.o.By)
			restored = err == nil && tag.RowsAffected() == 1
			return err
		})
		if err != nil || !restored {
			r.res.problem("code", string(c.Slug), "the link \""+name+"\" was not restored: its address is in use")
		}
	}
	return nil
}

// joinRequest restores the switch of one lock. The request link and the
// updates it causes belong to the bot that made it, so under another token the
// switch comes back off and is reported.
func (r *restorer) joinRequest(ctx context.Context, tx pgx.Tx, l backup.Lock) error {
	if !l.JoinRequest || l.Kind != "chat" {
		return nil
	}
	if !r.res.TokenMatch || !strings.HasPrefix(l.RequestURL, "https://") {
		r.res.problem("lock", l.Title, "\"a join request is enough\" was left off: switch it on again for this bot")
		return nil
	}
	_, err := tx.Exec(ctx, `update instance_locks set join_request = true, request_url = $2 where chat_id = $1`, l.ChatID, l.RequestURL)
	return err
}
