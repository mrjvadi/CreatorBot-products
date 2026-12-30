package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// HelperKey is the sealed key the helper service gave this instance, or nil.
func (s *Store) HelperKey(ctx context.Context) ([]byte, error) {
	var key []byte
	err := s.pool.QueryRow(ctx, `select key_sealed from helper_state`).Scan(&key)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return key, wrap("helper key", err)
}

// SaveHelperKey replaces it.
func (s *Store) SaveHelperKey(ctx context.Context, sealed []byte) error {
	_, err := s.pool.Exec(ctx, `insert into helper_state (key_sealed) values ($1)
		on conflict (instance_id) do update set key_sealed = $1, updated_at = now()`, sealed)
	return wrap("save helper key", err)
}

// HelperPost is one post made at once through a helper.
type HelperPost struct {
	Chat     int64
	Message  int64
	Banner   int32
	Helper   string
	PostedAt time.Time
}

// SaveHelperPost records it.
func (s *Store) SaveHelperPost(ctx context.Context, p HelperPost) error {
	_, err := s.pool.Exec(ctx, `insert into helper_posts (chat_id, message_id, banner_id, helper) values ($1, $2, $3, $4)
		on conflict do nothing`, p.Chat, p.Message, p.Banner, p.Helper)
	return wrap("save helper post", err)
}

// HelperPosts are the newest of them.
func (s *Store) HelperPosts(ctx context.Context) ([]HelperPost, error) {
	rows, err := s.pool.Query(ctx, `select chat_id, message_id, banner_id, helper, posted_at from helper_posts
		order by posted_at desc limit 100`)
	if err != nil {
		return nil, wrap("helper posts", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[HelperPost])
	return out, wrap("helper posts", err)
}

// DeleteHelperPost forgets one.
func (s *Store) DeleteHelperPost(ctx context.Context, chat, message int64) error {
	_, err := s.pool.Exec(ctx, `delete from helper_posts where chat_id = $1 and message_id = $2`, chat, message)
	return wrap("delete helper post", err)
}

// SetBannerContent gives a banner a new main post (message, content, name and
// buttons of a normalized spec), if it is still at
// version; ErrStale otherwise.
func (s *Store) SetBannerContent(ctx context.Context, id int32, version, source, main int64, spec banner.Spec) (Banner, error) {
	if spec.Buttons == nil {
		spec.Buttons = [][]banner.Button{} // the column holds a list
	}
	tag, err := s.pool.Exec(ctx, `update banners set source_chat_id = $3, main_message_id = $4, content = $5, name = $6, buttons = $7,
		version = version + 1, updated_at = now() where id = $1 and version = $2 and archived_at is null`,
		id, version, source, main, jsonArg(spec.Content), spec.Name, jsonArg(spec.Buttons))
	if err != nil {
		return Banner{}, wrap("set banner content", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Banner(ctx, id); err != nil {
			return Banner{}, err
		}
		return Banner{}, ErrStale
	}
	return s.Banner(ctx, id)
}
