package store

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/mrjvadi/products/promo/internal/banner"
)

// ChannelTag is a node of the tree of channel tags; Parent 0 is a root.
type ChannelTag struct {
	ID     int32
	Name   string
	Parent int32
}

// ChannelTags lists the tree, parents before their children by name.
func (s *Store) ChannelTags(ctx context.Context) ([]ChannelTag, error) {
	rows, err := s.pool.Query(ctx, `select id, name, coalesce(parent_id, 0) from channel_tags order by coalesce(parent_id, 0), lower(name), id`)
	if err != nil {
		return nil, wrap("channel tags", err)
	}
	defer rows.Close()
	out := []ChannelTag{}
	for rows.Next() {
		var t ChannelTag
		if err := rows.Scan(&t.ID, &t.Name, &t.Parent); err != nil {
			return nil, wrap("channel tags", err)
		}
		out = append(out, t)
	}
	return out, wrap("channel tags", rows.Err())
}

func nodes(ts []ChannelTag) []banner.TagNode {
	out := make([]banner.TagNode, len(ts))
	for i, t := range ts {
		out[i] = banner.TagNode{ID: t.ID, Parent: t.Parent}
	}
	return out
}

func cleanChannelTag(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > MaxTagName {
		return "", fmt.Errorf("tag name: %w: 1 to %d characters", ErrInvalid, MaxTagName)
	}
	return name, nil
}

// CreateChannelTag adds a tag under parent (0: at the root). The same name
// twice under one parent is ErrConflict.
func (s *Store) CreateChannelTag(ctx context.Context, name string, parent int32) (ChannelTag, error) {
	name, err := cleanChannelTag(name)
	if err != nil {
		return ChannelTag{}, err
	}
	t := ChannelTag{Name: name, Parent: parent}
	err = s.pool.QueryRow(ctx, `insert into channel_tags (name, parent_id) values ($1, nullif($2, 0)) returning id`, name, parent).Scan(&t.ID)
	return t, wrap("create channel tag", err)
}

// UpdateChannelTag renames a tag and moves it under parent (0: root). A tag
// cannot move under itself or one of its own descendants.
func (s *Store) UpdateChannelTag(ctx context.Context, id int32, name string, parent int32) (ChannelTag, error) {
	name, err := cleanChannelTag(name)
	if err != nil {
		return ChannelTag{}, err
	}
	all, err := s.ChannelTags(ctx)
	if err != nil {
		return ChannelTag{}, err
	}
	if parent != 0 && banner.Descendants(nodes(all), []int32{id})[parent] {
		return ChannelTag{}, fmt.Errorf("move channel tag: %w: a tag cannot sit under itself", ErrInvalid)
	}
	t := ChannelTag{ID: id, Name: name, Parent: parent}
	tag, err := s.pool.Exec(ctx, `update channel_tags set name = $2, parent_id = nullif($3, 0) where id = $1`, id, name, parent)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return t, wrap("update channel tag", err)
}

// DeleteChannelTag removes a tag; its children move to the root and the
// channels lose the tag.
func (s *Store) DeleteChannelTag(ctx context.Context, id int32) error {
	tag, err := s.pool.Exec(ctx, `delete from channel_tags where id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		err = ErrNotFound
	}
	return wrap("delete channel tag", err)
}
