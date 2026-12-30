package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/kit/joinlink"

	"github.com/mrjvadi/products/member/internal/settings"
)

// Channel states.
const (
	StateOK   = channels.StateOK
	StateLost = channels.StateLost
)

// Rights is what the bot last saw about itself in a chat.
type Rights = channels.Rights

// Channel is a chat the bot administers (or did).
type Channel struct {
	ChatID         int64
	Title          string
	Username       string
	InviteURL      string
	State          string
	Reason         string // why it is lost; "" while ok
	IsAdmin        bool
	Rights         Rights
	AcceptRequests bool
	AddedBy        int64
	LostAt         *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
	// LinkSource says who provides InviteURL.
	LinkSource joinlink.Source
	// LinkLegacy: the channel is older than the choice of source and nobody
	// has made it yet.
	LinkLegacy bool
}

// OK reports whether the bot can serve answers about the channel.
func (c Channel) OK() bool { return c.State == StateOK }

// URL is where a person can join: the invite link the bot made, else the
// public t.me link, else "".
func (c Channel) URL() string {
	switch {
	case c.InviteURL != "":
		return c.InviteURL
	case c.Username != "":
		return "https://t.me/" + c.Username
	}
	return ""
}

const channelCols = `chat_id, title, username, invite_url, state, reason, is_admin, can_invite_users, can_post_messages,
	can_edit_messages, can_delete_messages, accept_requests, added_by, lost_at, created_at, updated_at, link_source, link_legacy`

func scanChannel(r pgx.Row) (Channel, error) {
	var c Channel
	err := r.Scan(&c.ChatID, &c.Title, &c.Username, &c.InviteURL, &c.State, &c.Reason, &c.IsAdmin, &c.Rights.InviteUsers,
		&c.Rights.PostMessages, &c.Rights.EditMessages, &c.Rights.DeleteMessage, &c.AcceptRequests, &c.AddedBy,
		&c.LostAt, &c.CreatedAt, &c.UpdatedAt, &c.LinkSource, &c.LinkLegacy)
	return c, err
}

// Channel returns one chat or ErrNotFound.
func (s *Store) Channel(ctx context.Context, chatID int64) (Channel, error) {
	c, err := scanChannel(s.pool.QueryRow(ctx, `select `+channelCols+` from channels where chat_id = $1`, chatID))
	return c, wrap("channel", err)
}

// Channels lists them by title.
func (s *Store) Channels(ctx context.Context) ([]Channel, error) {
	rows, err := s.pool.Query(ctx, `select `+channelCols+` from channels order by title, chat_id`)
	if err != nil {
		return nil, wrap("channels", err)
	}
	defer rows.Close()
	var out []Channel
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, wrap("channels", err)
		}
		out = append(out, c)
	}
	return out, wrap("channels", rows.Err())
}

// ChannelCounts is how many channels there are, and how many are lost.
func (s *Store) ChannelCounts(ctx context.Context) (total, lost int, err error) {
	err = s.pool.QueryRow(ctx, `select count(*), count(*) filter (where state = 'lost') from channels`).Scan(&total, &lost)
	return total, lost, wrap("channel counts", err)
}

// Observation is what the bot learned about its own standing in a chat.
type Observation = channels.Observation

// Outcome says what an Observation changed (see channels.Outcome); Channel is
// this bot's full row, with the link and the request switch.
type Outcome struct {
	Channel   Channel
	Created   bool
	WentLost  bool
	Recovered bool
}

// Observe records the bot's standing in a chat through the shared registry
// table (channels.PG): a loss or a recovery is reported once.
func (s *Store) Observe(ctx context.Context, o Observation) (Outcome, error) {
	out, err := channels.PG{Pool: s.pool}.Observe(ctx, o)
	if err != nil {
		return Outcome{}, err
	}
	if out.Created {
		if err := s.startLinkSource(ctx, o.ChatID); err != nil {
			return Outcome{}, err
		}
	}
	c, err := s.Channel(ctx, o.ChatID)
	return Outcome{Channel: c, Created: out.Created, WentLost: out.WentLost, Recovered: out.Recovered}, err
}

// SetAcceptRequests changes whether a pending join request lets a user pass.
func (s *Store) SetAcceptRequests(ctx context.Context, chatID int64, on bool) (Channel, error) {
	c, err := scanChannel(s.pool.QueryRow(ctx, `update channels set accept_requests = $2, updated_at = now()
		where chat_id = $1 returning `+channelCols, chatID, on))
	return c, wrap("set accept requests", err)
}

// startLinkSource gives a new channel the owner's default source: the bot's,
// unless the auto-link setting is off.
func (s *Store) startLinkSource(ctx context.Context, chatID int64) error {
	_, err := s.pool.Exec(ctx, `update channels set link_source = case
		when exists (select 1 from settings where key = $2 and value = '0') then 'own' else 'bot' end
		where chat_id = $1`, chatID, settings.KeyAutoLink)
	return wrap("start link source", err)
}

// SetLink stores who provides a channel's link and the link people are sent
// to. It records the source as chosen.
func (s *Store) SetLink(ctx context.Context, chatID int64, link joinlink.State) error {
	tag, err := s.pool.Exec(ctx, `update channels set invite_url = $2, link_source = $3, link_legacy = false, updated_at = now()
		where chat_id = $1`, chatID, link.URL, link.Source)
	if err == nil && tag.RowsAffected() == 0 {
		err = pgx.ErrNoRows
	}
	return wrap("set link", err)
}
