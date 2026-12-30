package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// Banner is a banner as stored.
type Banner struct {
	banner.Banner
	Version   int64
	CreatedBy int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

const bannerCols = `id, name, source_chat_id, main_message_id, keep_as_last, pin, delete_previous, buttons, version, created_by, created_at, updated_at,
	stay_full_cycle, lifetime_minutes, reply_mode, repeat_every_minutes, repeat_delete_minutes, premium, content`

func scanBanner(r pgx.Row) (Banner, error) {
	var b Banner
	var full bool
	var life, every, del int
	var mode string
	err := r.Scan(&b.ID, &b.Name, &b.Source, &b.Main, &b.KeepAsLast, &b.Pin, &b.DeletePrevious, &jsonOf{&b.Buttons},
		&b.Version, &b.CreatedBy, &b.CreatedAt, &b.UpdatedAt,
		&full, &life, &mode, &every, &del, &b.Premium, &jsonOf{&b.Content})
	if b.Buttons == nil {
		b.Buttons = [][]banner.Button{}
	}
	if !full {
		b.Lifetime = time.Duration(life) * time.Minute
	}
	b.ReplyMode = banner.ReplyMode(mode)
	b.RepeatEvery, b.RepeatDelete = time.Duration(every)*time.Minute, time.Duration(del)*time.Minute
	return b, err
}

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// repliesOf loads the replies of the given banners, in order.
func repliesOf(ctx context.Context, q queryer, ids []int32) (map[int32][]banner.Reply, error) {
	rows, err := q.Query(ctx, `select banner_id, message_id, duration_minutes, content from banner_replies
		where banner_id = any($1) order by banner_id, position`, ids)
	if err != nil {
		return nil, wrap("banner replies", err)
	}
	defer rows.Close()
	out := map[int32][]banner.Reply{}
	for rows.Next() {
		var id int32
		var r banner.Reply
		var mins int
		if err := rows.Scan(&id, &r.Message, &mins, &jsonOf{&r.Content}); err != nil {
			return nil, wrap("banner replies", err)
		}
		r.Duration = time.Duration(mins) * time.Minute
		out[id] = append(out[id], r)
	}
	return out, wrap("banner replies", rows.Err())
}

func withReplies(ctx context.Context, q queryer, bs []Banner) ([]Banner, error) {
	ids := make([]int32, len(bs))
	for i, b := range bs {
		ids[i] = b.ID
	}
	rs, err := repliesOf(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	for i := range bs {
		bs[i].Replies = rs[bs[i].ID]
	}
	return bs, nil
}

// Banner returns one banner with its replies, or ErrNotFound.
func (s *Store) Banner(ctx context.Context, id int32) (Banner, error) {
	b, err := scanBanner(s.pool.QueryRow(ctx, `select `+bannerCols+` from banners where id = $1 and archived_at is null`, id))
	if err != nil {
		return Banner{}, wrap("banner", err)
	}
	bs, err := withReplies(ctx, s.pool, []Banner{b})
	if err != nil {
		return Banner{}, err
	}
	return bs[0], nil
}

// Banners lists them, newest first.
func (s *Store) Banners(ctx context.Context) ([]Banner, error) {
	rows, err := s.pool.Query(ctx, `select `+bannerCols+` from banners where archived_at is null order by id desc`)
	if err != nil {
		return nil, wrap("banners", err)
	}
	defer rows.Close()
	out := []Banner{}
	for rows.Next() {
		b, err := scanBanner(rows)
		if err != nil {
			return nil, wrap("banners", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, wrap("banners", err)
	}
	rows.Close()
	return withReplies(ctx, s.pool, out)
}

// saveReplies replaces a banner's replies. A reply the editor sends without its
// content (the panel only reorders and retimes) keeps the content it had.
func saveReplies(ctx context.Context, tx pgx.Tx, id int32, rs []banner.ReplySpec) error {
	kept, err := contentsOf(ctx, tx, id)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `delete from banner_replies where banner_id = $1`, id); err != nil {
		return wrap("save replies", err)
	}
	for i, r := range rs {
		c := r.Content
		if c.Text == "" {
			c = kept[r.Message]
		}
		if _, err := tx.Exec(ctx, `insert into banner_replies (banner_id, position, message_id, duration_minutes, content) values ($1,$2,$3,$4,$5)`,
			id, i, r.Message, r.Minutes, jsonArg(c)); err != nil {
			return wrap("save replies", err)
		}
	}
	return nil
}

func contentsOf(ctx context.Context, tx pgx.Tx, id int32) (map[int64]banner.Content, error) {
	rows, err := tx.Query(ctx, `select message_id, content from banner_replies where banner_id = $1`, id)
	if err != nil {
		return nil, wrap("reply contents", err)
	}
	defer rows.Close()
	out := map[int64]banner.Content{}
	for rows.Next() {
		var m int64
		var c banner.Content
		if err := rows.Scan(&m, &jsonOf{&c}); err != nil {
			return nil, wrap("reply contents", err)
		}
		out[m] = c
	}
	return out, wrap("reply contents", rows.Err())
}

// CreateBanner stores a banner whose content is message main in the chat
// source (the admin's chat with the bot).
func (s *Store) CreateBanner(ctx context.Context, source, main int64, spec banner.Spec, by int64) (Banner, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return Banner{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Banner{}, wrap("create banner", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var id int32
	if err := tx.QueryRow(ctx, `insert into banners (name, source_chat_id, main_message_id, keep_as_last, pin, delete_previous, buttons, created_by,
		stay_full_cycle, lifetime_minutes, reply_mode, repeat_every_minutes, repeat_delete_minutes, premium, content)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15) returning id`, spec.Name, source, main, spec.KeepAsLast, spec.Pin,
		spec.DeletePrevious, jsonArg(spec.Buttons), by, spec.StayFullCycle, spec.LifetimeMinutes, spec.ReplyMode, spec.RepeatEvery,
		spec.RepeatDelete, spec.Premium, jsonArg(spec.Content)).Scan(&id); err != nil {
		return Banner{}, wrap("create banner", err)
	}
	if err := saveReplies(ctx, tx, id, spec.Replies); err != nil {
		return Banner{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Banner{}, wrap("create banner", err)
	}
	return s.Banner(ctx, id)
}

// UpdateBanner replaces a banner's settings and replies if it is still at
// version; ErrStale otherwise.
func (s *Store) UpdateBanner(ctx context.Context, id int32, version int64, spec banner.Spec) (Banner, error) {
	spec, err := spec.Normalize()
	if err != nil {
		return Banner{}, err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Banner{}, wrap("update banner", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `update banners set name=$3, keep_as_last=$4, pin=$5, delete_previous=$6, buttons=$7,
		stay_full_cycle=$8, lifetime_minutes=$9, reply_mode=$10, repeat_every_minutes=$11, repeat_delete_minutes=$12, premium=$13,
		version = version + 1, updated_at = now() where id = $1 and version = $2 and archived_at is null`, id, version, spec.Name, spec.KeepAsLast, spec.Pin,
		spec.DeletePrevious, jsonArg(spec.Buttons), spec.StayFullCycle, spec.LifetimeMinutes, spec.ReplyMode, spec.RepeatEvery,
		spec.RepeatDelete, spec.Premium)
	if err != nil {
		return Banner{}, wrap("update banner", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Banner(ctx, id); err != nil {
			return Banner{}, err
		}
		return Banner{}, ErrStale
	}
	if err := saveReplies(ctx, tx, id, spec.Replies); err != nil {
		return Banner{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Banner{}, wrap("update banner", err)
	}
	return s.Banner(ctx, id)
}

// AddReply appends a reply message to a banner (the bot flow's «ریپلی»).
func (s *Store) AddReply(ctx context.Context, id int32, message int64, minutes int, content banner.Content) (Banner, error) {
	if minutes < 1 || minutes > banner.MaxMinutes {
		return Banner{}, &banner.FieldError{Field: "replies", Why: "1 to 10080 minutes"}
	}
	tag, err := s.pool.Exec(ctx, `insert into banner_replies (banner_id, position, message_id, duration_minutes, content)
		select b.id, coalesce((select max(position) + 1 from banner_replies r where r.banner_id = b.id), 0), $2, $3, $5
		from banners b where b.id = $1 and b.archived_at is null and (select count(*) from banner_replies r where r.banner_id = b.id) < $4`,
		id, message, minutes, banner.MaxReplies, jsonArg(content))
	if err != nil {
		return Banner{}, wrap("add reply", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Banner(ctx, id); err != nil {
			return Banner{}, err
		}
		return Banner{}, fmt.Errorf("add reply: %w: too many replies", ErrInvalid)
	}
	_, _ = s.pool.Exec(ctx, `update banners set version = version + 1, updated_at = now() where id = $1`, id)
	return s.Banner(ctx, id)
}

// DeleteBanner archives a banner that is not on display: it leaves the lists
// and its campaigns, its planned sends are cancelled, its reports stay.
func (s *Store) DeleteBanner(ctx context.Context, id int32) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("delete banner", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `update banners b set archived_at = now() where b.id = $1 and b.archived_at is null and not exists
		(select 1 from reservations r where r.banner_id = b.id and r.state = 'live')`, id)
	if err != nil {
		return wrap("delete banner", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Banner(ctx, id); err != nil {
			return err
		}
		return fmt.Errorf("delete banner: %w: it is on display now", ErrInvalid)
	}
	for _, q := range []string{`delete from campaign_banners where banner_id = $1`,
		`update jobs set state = 'cancelled', updated_at = now() where state in ('pending', 'running')
			and reservation_id in (select id from reservations where banner_id = $1 and state = 'planned')`,
		`update reservations set state = 'cancelled', updated_at = now() where banner_id = $1 and state = 'planned'`} {
		if _, err := tx.Exec(ctx, q, id); err != nil {
			return wrap("delete banner", err)
		}
	}
	return wrap("delete banner", tx.Commit(ctx))
}
