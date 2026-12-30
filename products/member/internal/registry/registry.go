// Package registry keeps the list of channels the member bot administers
// true. The rule itself (M3: only an admin of this bot may add a channel; M4:
// losing the rights is noticed at once and told to the owner once) lives in
// kit/channels, shared with the promo bot; what is the member bot's own is
// here: the right it needs (to invite), its sentences, its notice switch, and
// the invite link it makes for a private channel.
package registry

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/kit/joinlink"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/rules"
	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
)

// Telegram is the part of the Bot API the registry uses; *tg.Client implements it.
type Telegram interface {
	GetChatMember(ctx context.Context, chatID, userID int64) (tg.ChatMember, error)
	GetChat(ctx context.Context, ref string) (tg.Chat, error)
	LeaveChat(ctx context.Context, chatID int64) error
	CreateChatInviteLink(ctx context.Context, chatID int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error)
}

// Store is the part of the store the registry uses.
type Store interface {
	IsAdmin(ctx context.Context, id int64) (bool, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	Channel(ctx context.Context, chatID int64) (store.Channel, error)
	Channels(ctx context.Context) ([]store.Channel, error)
	Observe(ctx context.Context, o store.Observation) (store.Outcome, error)
	SetLink(ctx context.Context, chatID int64, link joinlink.State) error
	Settings(ctx context.Context) (map[string]string, error)
}

// Notifier sends a private message to someone who runs the bot.
type Notifier = channels.Notifier

// InviteLinkName is the name of the link the bot makes for a private channel.
const InviteLinkName = "member"

// Registry is safe for concurrent use.
type Registry struct {
	*channels.Registry
	tg  Telegram
	st  Store
	log *slog.Logger
	// Lost and Healthy are told when a channel goes out of reach and each time
	// it is seen healthy. Optional; set before the loops start.
	Lost, Healthy func(ctx context.Context, chatID int64)
}

// New builds a registry. botID is the bot's own Telegram id.
func New(t Telegram, s Store, n Notifier, botID int64, now func() time.Time, log *slog.Logger) *Registry {
	if log == nil {
		log = slog.Default()
	}
	r := &Registry{tg: t, st: s, log: log}
	r.Registry = channels.New(t, shared{s}, n, botcopy.Channels{}, channels.Options{Need: rules.Need, NoticesOn: r.noticesOn, After: r.after, OnLost: r.onLost},
		botID, now, log)
	return r
}

func (r *Registry) after(ctx context.Context, c channels.Channel) {
	r.ensureLink(ctx, c)
	if r.Healthy != nil {
		r.Healthy(ctx, c.ChatID)
	}
}

func (r *Registry) onLost(ctx context.Context, c channels.Channel) {
	if r.Lost != nil {
		r.Lost(ctx, c.ChatID)
	}
}

// Recheck asks Telegram about the bot's own standing in one channel and
// records the answer; it returns the full row.
func (r *Registry) Recheck(ctx context.Context, chatID int64) (store.Channel, error) {
	if _, err := r.Registry.Recheck(ctx, chatID); err != nil {
		return store.Channel{}, err
	}
	return r.st.Channel(ctx, chatID)
}

func (r *Registry) noticesOn(ctx context.Context) bool {
	vals, err := r.st.Settings(ctx)
	if err != nil {
		r.log.Warn("reading settings", "err", err)
		return true
	}
	return settings.Set(vals).On(settings.KeyNotify)
}

// ensureLink makes the invite link of a private channel whose link is the
// bot's, once. Best effort: a channel without one is still served. A channel
// with a public address shows that until somebody asks for an invite link.
func (r *Registry) ensureLink(ctx context.Context, shared channels.Channel) {
	c, err := r.st.Channel(ctx, shared.ChatID)
	if err != nil || c.Username != "" || c.InviteURL != "" || !r.makesLink(ctx, c) {
		return
	}
	res, err := joinlink.Make(ctx, r.tg, joinlink.Chat{ID: c.ChatID, CanInvite: c.Rights.InviteUsers},
		joinlink.Want{Name: InviteLinkName, CreatesJoinRequest: c.AcceptRequests})
	if err != nil {
		r.log.Info("making an invite link", "chat", c.ChatID, "err", err)
		return
	}
	if err := r.st.SetLink(ctx, c.ChatID, res.State); err != nil {
		r.log.Warn("storing an invite link", "chat", c.ChatID, "err", err)
	}
}

// makesLink: the bot's own channels, and those from before the choice while
// the auto-link setting is on. An admin's own link is never made for them.
func (r *Registry) makesLink(ctx context.Context, c store.Channel) bool {
	if c.LinkSource == joinlink.Bot {
		return true
	}
	if !c.LinkLegacy {
		return false
	}
	vals, err := r.st.Settings(ctx)
	return err != nil || settings.Set(vals).On(settings.KeyAutoLink)
}

// shared shows the member store to kit/channels.
type shared struct{ Store }

func (s shared) Owners(ctx context.Context) ([]int64, error) {
	as, err := s.Store.Admins(ctx)
	var out []int64
	for _, a := range as {
		if a.IsOwner {
			out = append(out, a.TelegramID)
		}
	}
	return out, err
}

func (s shared) Channel(ctx context.Context, chatID int64) (channels.Channel, error) {
	c, err := s.Store.Channel(ctx, chatID)
	return viewOf(c), err
}

func (s shared) Channels(ctx context.Context) ([]channels.Channel, error) {
	cs, err := s.Store.Channels(ctx)
	out := make([]channels.Channel, len(cs))
	for i, c := range cs {
		out[i] = viewOf(c)
	}
	return out, err
}

func (s shared) Observe(ctx context.Context, o channels.Observation) (channels.Outcome, error) {
	out, err := s.Store.Observe(ctx, o)
	return channels.Outcome{Channel: viewOf(out.Channel), Created: out.Created, WentLost: out.WentLost, Recovered: out.Recovered}, err
}

func viewOf(c store.Channel) channels.Channel {
	return channels.Channel{ChatID: c.ChatID, Title: c.Title, Username: c.Username, State: c.State, Reason: c.Reason,
		IsAdmin: c.IsAdmin, Rights: c.Rights, AddedBy: c.AddedBy, LostAt: c.LostAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}
