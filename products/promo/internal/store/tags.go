package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// Tag is a name the owner puts on connected bots.
type Tag struct {
	ID   int32
	Name string
}

// MaxTagName is the longest tag name, in characters.
const MaxTagName = 32

func cleanTag(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n == 0 || n > MaxTagName {
		return "", fmt.Errorf("tag name: %w: 1 to %d characters", ErrInvalid, MaxTagName)
	}
	return name, nil
}

// Tags lists the tags by name.
func (s *Store) Tags(ctx context.Context) ([]Tag, error) {
	rows, err := s.pool.Query(ctx, `select id, name from tags order by lower(name), id`)
	if err != nil {
		return nil, wrap("tags", err)
	}
	defer rows.Close()
	out := []Tag{}
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name); err != nil {
			return nil, wrap("tags", err)
		}
		out = append(out, t)
	}
	return out, wrap("tags", rows.Err())
}

// CreateTag makes a tag; the same name in other letter case is ErrConflict.
func (s *Store) CreateTag(ctx context.Context, name string) (Tag, error) {
	name, err := cleanTag(name)
	if err != nil {
		return Tag{}, err
	}
	t := Tag{Name: name}
	err = s.pool.QueryRow(ctx, `insert into tags (name) values ($1) returning id`, name).Scan(&t.ID)
	return t, wrap("create tag", err)
}

// RenameTag changes a tag's name.
func (s *Store) RenameTag(ctx context.Context, id int32, name string) (Tag, error) {
	name, err := cleanTag(name)
	if err != nil {
		return Tag{}, err
	}
	t := Tag{ID: id}
	err = s.pool.QueryRow(ctx, `update tags set name = $2 where id = $1 returning name`, id, name).Scan(&t.Name)
	return t, wrap("rename tag", err)
}

// DeleteTag removes a tag from every bot and every ad's target list. An ad
// that targeted only this tag then reaches no bot, which the panel shows.
func (s *Store) DeleteTag(ctx context.Context, id int32) error {
	tag, err := s.pool.Exec(ctx, `delete from tags where id = $1`, id)
	if err != nil {
		return wrap("delete tag", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("delete tag: %w", ErrNotFound)
	}
	return nil
}

// BotTags is the tag ids of every bot that has any, by link address.
func (s *Store) BotTags(ctx context.Context) (map[string][]int32, error) {
	rows, err := s.pool.Query(ctx, `select bot, tag_id from bot_tags order by bot, tag_id`)
	if err != nil {
		return nil, wrap("bot tags", err)
	}
	defer rows.Close()
	out := map[string][]int32{}
	for rows.Next() {
		var (
			bot string
			id  int32
		)
		if err := rows.Scan(&bot, &id); err != nil {
			return nil, wrap("bot tags", err)
		}
		out[bot] = append(out[bot], id)
	}
	return out, wrap("bot tags", rows.Err())
}

// SetBotTags makes tagIDs exactly the tags of the bot. A tag that does not
// exist is ErrInvalid; nothing changes then.
func (s *Store) SetBotTags(ctx context.Context, bot string, tagIDs []int32) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("set bot tags", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := replaceBotTags(ctx, tx, bot, tagIDs); err != nil {
		return err
	}
	return wrap("set bot tags", tx.Commit(ctx))
}

func replaceBotTags(ctx context.Context, tx pgx.Tx, bot string, tagIDs []int32) error {
	var n int
	if err := tx.QueryRow(ctx, `select count(*) from tags where id = any($1)`, tagIDs).Scan(&n); err != nil {
		return wrap("set bot tags", err)
	}
	if n != len(tagIDs) {
		return fmt.Errorf("set bot tags: %w: a tag does not exist", ErrInvalid)
	}
	if _, err := tx.Exec(ctx, `delete from bot_tags where bot = $1`, bot); err != nil {
		return wrap("set bot tags", err)
	}
	_, err := tx.Exec(ctx, `insert into bot_tags (bot, tag_id) select $1, unnest($2::int[]) on conflict do nothing`, bot, tagIDs)
	return wrap("set bot tags", err)
}

// BotNum is the short number of a connected bot, made on first use; the
// same bot always gets the same number, also when two callers are first at once.
func (s *Store) BotNum(ctx context.Context, bot string) (int32, error) {
	var err error
	for range 3 {
		var num int32
		// The insert yields nothing when another caller made the row a moment
		// before; its commit may not be visible to the select of this same
		// statement, so the whole statement is simply tried again.
		err = s.pool.QueryRow(ctx, `with ins as (insert into bot_nums (bot) values ($1) on conflict do nothing returning num)
			select num from ins union all select num from bot_nums where bot = $1`, bot).Scan(&num)
		if err == nil {
			return num, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			break
		}
	}
	return 0, wrap("bot number", err)
}
