package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// PreviewChat is a channel or group a code can be previewed in (P-36, P-90).
type PreviewChat struct {
	ChatID    int64
	Title     string
	CreatedAt time.Time
}

// MaxPreviewChats bounds the list: a preview goes to every one of them, so an
// unbounded list is an unbounded fan-out per click.
const MaxPreviewChats = 20

// PreviewChats lists the preview chats, oldest first.
func (s *Store) PreviewChats(ctx context.Context) ([]PreviewChat, error) {
	rows, err := s.pool.Query(ctx, `select chat_id, title, created_at from preview_chats order by created_at, chat_id`)
	if err != nil {
		return nil, wrap("list preview chats", err)
	}
	defer rows.Close()
	var out []PreviewChat
	for rows.Next() {
		var p PreviewChat
		if err := rows.Scan(&p.ChatID, &p.Title, &p.CreatedAt); err != nil {
			return nil, wrap("list preview chats", err)
		}
		out = append(out, p)
	}
	return out, wrap("list preview chats", rows.Err())
}

// AddPreviewChat adds a chat, or renames it when it is already there.
func (s *Store) AddPreviewChat(ctx context.Context, chatID int64, title string) error {
	title = strings.TrimSpace(title)
	if chatID == 0 {
		return fmt.Errorf("a preview chat needs a chat id: %w", ErrInvalid)
	}
	if len([]rune(title)) > 120 {
		return fmt.Errorf("the title is longer than 120 characters: %w", ErrInvalid)
	}
	var n int
	var exists bool
	if err := s.pool.QueryRow(ctx, `select count(*), coalesce(bool_or(chat_id = $1), false) from preview_chats`, chatID).Scan(&n, &exists); err != nil {
		return wrap("add preview chat", err)
	}
	if !exists && n >= MaxPreviewChats {
		return fmt.Errorf("at most %d preview chats: %w", MaxPreviewChats, ErrInvalid)
	}
	_, err := s.pool.Exec(ctx, `
		insert into preview_chats (chat_id, title) values ($1, $2)
		on conflict (instance_id, chat_id) do update set title = excluded.title`, chatID, title)
	return wrap("add preview chat", err)
}

// RemovePreviewChat removes one; ErrNotFound when it was not there.
func (s *Store) RemovePreviewChat(ctx context.Context, chatID int64) error {
	tag, err := s.pool.Exec(ctx, `delete from preview_chats where chat_id = $1`, chatID)
	if err != nil {
		return wrap("remove preview chat", err)
	}
	if tag.RowsAffected() == 0 {
		return wrap("remove preview chat", ErrNotFound)
	}
	return nil
}
