package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/promo/internal/banner"
)

// Channel is a chat the bot administers (or did), with what the promo bot
// adds to the shared record: how many members it has and its tags.
type Channel struct {
	channels.Channel
	MemberCount int
	CountedAt   *time.Time
	Tags        []int32
}

// Missing lists the rights this product needs that the bot lacks there.
func (c Channel) Missing() []string { return channels.Missing(c.Rights, banner.Need) }

const channelSelect = `select c.chat_id, c.title, c.username, c.state, c.reason, c.is_admin, c.can_invite_users, c.can_post_messages,
	c.can_edit_messages, c.can_delete_messages, c.added_by, c.lost_at, c.created_at, c.updated_at, c.member_count, c.counted_at,
	coalesce(array_agg(l.tag_id order by l.tag_id) filter (where l.tag_id is not null), '{}')
	from channels c left join channel_tag_links l on l.instance_id = c.instance_id and l.chat_id = c.chat_id `

func scanChannel(r pgx.Row) (Channel, error) {
	var c Channel
	err := r.Scan(&c.ChatID, &c.Title, &c.Username, &c.State, &c.Reason, &c.IsAdmin, &c.Rights.InviteUsers, &c.Rights.PostMessages,
		&c.Rights.EditMessages, &c.Rights.DeleteMessage, &c.AddedBy, &c.LostAt, &c.CreatedAt, &c.UpdatedAt, &c.MemberCount,
		&c.CountedAt, &c.Tags)
	return c, err
}

// Channel returns one chat or ErrNotFound.
func (s *Store) Channel(ctx context.Context, chatID int64) (Channel, error) {
	c, err := scanChannel(s.pool.QueryRow(ctx, channelSelect+`where c.chat_id = $1 group by c.instance_id, c.chat_id`, chatID))
	return c, wrap("channel", err)
}

// Channels lists them by title.
func (s *Store) Channels(ctx context.Context) ([]Channel, error) {
	rows, err := s.pool.Query(ctx, channelSelect+`group by c.instance_id, c.chat_id order by c.title, c.chat_id`)
	if err != nil {
		return nil, wrap("channels", err)
	}
	defer rows.Close()
	out := []Channel{}
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, wrap("channels", err)
		}
		out = append(out, c)
	}
	return out, wrap("channels", rows.Err())
}

// Registry is the shared registry of kit/channels over this store's channels
// table: the bot's own standing in chats.
func (s *Store) Registry() channels.Store { return registryStore{PG: channels.PG{Pool: s.pool}, s: s} }

type registryStore struct {
	channels.PG
	s *Store
}

func (r registryStore) IsAdmin(ctx context.Context, id int64) (bool, error) {
	return r.s.IsAdmin(ctx, id)
}
func (r registryStore) Owners(ctx context.Context) ([]int64, error) { return r.s.OwnerIDs(ctx) }

// SetMemberCount stores a channel's member count.
func (s *Store) SetMemberCount(ctx context.Context, chatID int64, n int, at time.Time) error {
	_, err := s.pool.Exec(ctx, `update channels set member_count = $2, counted_at = $3 where chat_id = $1`, chatID, n, at)
	return wrap("set member count", err)
}

// SetChannelTags makes tagIDs exactly the tags of a channel.
func (s *Store) SetChannelTags(ctx context.Context, chatID int64, tagIDs []int32) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return wrap("set channel tags", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `delete from channel_tag_links where chat_id = $1`, chatID); err != nil {
		return wrap("set channel tags", err)
	}
	for _, id := range tagIDs {
		if _, err := tx.Exec(ctx, `insert into channel_tag_links (chat_id, tag_id) values ($1, $2) on conflict do nothing`, chatID, id); err != nil {
			return wrap("set channel tags", err)
		}
	}
	return wrap("set channel tags", tx.Commit(ctx))
}

// PostButtons are the link buttons added under the other posts of a channel.
type PostButtons struct {
	Enabled bool
	Rows    [][]banner.Button
}

// PostButtons returns a channel's buttons; a channel with none set has
// Enabled false and no rows.
func (s *Store) PostButtons(ctx context.Context, chatID int64) (PostButtons, error) {
	var p PostButtons
	err := s.pool.QueryRow(ctx, `select enabled, rows from post_buttons where chat_id = $1`, chatID).Scan(&p.Enabled, &jsonOf{&p.Rows})
	if errors.Is(err, pgx.ErrNoRows) {
		return PostButtons{Rows: [][]banner.Button{}}, nil
	}
	if p.Rows == nil {
		p.Rows = [][]banner.Button{}
	}
	return p, wrap("post buttons", err)
}

// SetPostButtons stores them after validating the rows.
func (s *Store) SetPostButtons(ctx context.Context, chatID int64, p PostButtons) error {
	if p.Rows == nil {
		p.Rows = [][]banner.Button{}
	}
	if err := banner.ValidateButtons(p.Rows); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx, `insert into post_buttons (chat_id, enabled, rows) values ($1, $2, $3)
		on conflict (instance_id, chat_id) do update set enabled = $2, rows = $3, updated_at = now()`, chatID, p.Enabled, jsonArg(p.Rows))
	return wrap("set post buttons", err)
}
