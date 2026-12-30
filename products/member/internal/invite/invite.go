// Package invite makes the named invite links other bots ask for
// (member.invite) and reports how many people joined through them
// (member.stats). A named link is how a join is attributed to one ad on one
// bot: Telegram repeats the link's name on the join event, and the daily
// counters keep it.
package invite

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
)

// Refusals the caller can act on.
var (
	// ErrUnknownChannel: the chat is not one of the bot's channels.
	ErrUnknownChannel = errors.New("invite: not a channel of this bot")
	// ErrNoInviteRight: the bot is not admin there, or may not invite.
	ErrNoInviteRight = errors.New("invite: the bot has no right to create invite links there")
	// ErrOff: the owner switched new named links off.
	ErrOff = errors.New("invite: new links are switched off")
	// ErrTelegram: Telegram did not give a usable link.
	ErrTelegram = errors.New("invite: telegram made no link")
)

// Telegram is the part of the Bot API used; *tg.Client implements it.
type Telegram interface {
	CreateChatInviteLink(ctx context.Context, chatID int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error)
}

// Store is the part of the store used.
type Store interface {
	Channel(ctx context.Context, chatID int64) (store.Channel, error)
	InviteLink(ctx context.Context, chatID int64, name string) (string, error)
	KeepInviteLink(ctx context.Context, chatID int64, name, url string) (string, error)
	NameCounts(ctx context.Context, names []string, fromDay string) ([]store.NameDay, error)
}

// Switches is the owner's feature switches; *features.Service implements it.
type Switches interface {
	On(ctx context.Context, key string) bool
}

// Service is safe for concurrent use.
type Service struct {
	tg Telegram
	st Store
	sw Switches
}

// New builds the service.
func New(t Telegram, s Store, sw Switches) *Service { return &Service{tg: t, st: s, sw: sw} }

// Link returns the link named name for chatID, making it the first time. A
// stored link is returned even if the bot has since lost the right: it still
// works for the people who hold it.
func (s *Service) Link(ctx context.Context, chatID int64, name string) (string, error) {
	ch, err := s.st.Channel(ctx, chatID)
	if errors.Is(err, store.ErrNotFound) {
		return "", ErrUnknownChannel
	}
	if err != nil {
		return "", fmt.Errorf("invite: reading the channel: %w", err)
	}
	url, err := s.st.InviteLink(ctx, chatID, name)
	if err == nil {
		return url, nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return "", fmt.Errorf("invite: reading the stored link: %w", err)
	}
	if !s.sw.On(ctx, settings.FeatureNamedLinks) {
		return "", ErrOff
	}
	if !ch.OK() || !ch.IsAdmin || !ch.Rights.InviteUsers {
		return "", ErrNoInviteRight
	}
	made, err := s.tg.CreateChatInviteLink(ctx, chatID, tg.InviteLinkOpts{Name: name, CreatesJoinRequest: ch.AcceptRequests})
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrTelegram, err)
	}
	if !strings.HasPrefix(made.InviteLink, "https://") {
		return "", fmt.Errorf("%w: the link is not https", ErrTelegram)
	}
	kept, err := s.st.KeepInviteLink(ctx, chatID, name, made.InviteLink)
	if err != nil {
		return "", fmt.Errorf("invite: storing the link: %w", err)
	}
	return kept, nil
}

// Row is one name's joins on one day.
type Row struct {
	Name, Day string
	Joined    int64
}

// Stats returns the joins per name and day from fromDay on.
func (s *Service) Stats(ctx context.Context, names []string, fromDay string) ([]Row, error) {
	ds, err := s.st.NameCounts(ctx, names, fromDay)
	if err != nil {
		return nil, fmt.Errorf("invite: reading the counters: %w", err)
	}
	out := make([]Row, len(ds))
	for i, d := range ds {
		out[i] = Row{Name: d.Name, Day: d.Day, Joined: d.Joined}
	}
	return out, nil
}
