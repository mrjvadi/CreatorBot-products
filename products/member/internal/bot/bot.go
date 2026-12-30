// Package bot is the member bot's update loop. It does two jobs: it learns
// from Telegram (my_chat_member, chat_member, chat_join_request) and it talks
// to the people who run it, in private, through a few inline screens. It never
// speaks in a channel, deletes nothing there, and never approves or declines a
// join request (M10). Anyone who is not an admin of this bot gets one polite
// line and nothing else (M9).
package bot

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/emojilib"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/kit/updateloop"
	"github.com/mrjvadi/products/member/internal/admin"
	"github.com/mrjvadi/products/member/internal/botcopy"
	"github.com/mrjvadi/products/member/internal/store"
)

// AllowedUpdates is what the bot asks Telegram for. chat_member and
// chat_join_request arrive only when named here.
func AllowedUpdates() []string {
	return []string{"message", "callback_query", "my_chat_member", "chat_member", "chat_join_request"}
}

// Telegram is the part of the Bot API the bot uses; *tg.Client implements it.
type Telegram interface {
	GetUpdatesFor(ctx context.Context, offset int64, timeout time.Duration, allowed []string) ([]tg.Update, error)
	SendMessage(ctx context.Context, chatID int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error)
	EditMessageText(ctx context.Context, chatID, messageID int64, text string, kb *tg.InlineKeyboardMarkup) error
	AnswerCallbackQuery(ctx context.Context, id, text string, alert bool) error
}

// Store is the part of the store the screens use.
type Store interface {
	Admin(ctx context.Context, id int64) (admin.Admin, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	Channel(ctx context.Context, chatID int64) (store.Channel, error)
	Channels(ctx context.Context) ([]store.Channel, error)
	SetAcceptRequests(ctx context.Context, chatID int64, on bool) (store.Channel, error)
	Today(ctx context.Context, now time.Time) (map[int64]store.DayCount, error)
	Series(ctx context.Context, chatID int64, days int, now time.Time) ([]store.DayCount, error)
	LinkTotals(ctx context.Context, days int, now time.Time) ([]store.LinkCount, error)
}

// Registry is how the bot's own standing in chats is kept; *registry.Registry implements it.
type Registry interface {
	OnMyChatMember(ctx context.Context, u tg.ChatMemberUpdated)
	Recheck(ctx context.Context, chatID int64) (store.Channel, error)
}

// Events handles what happens to people in the channels.
type Events interface {
	OnChatMember(ctx context.Context, u tg.ChatMemberUpdated)
	OnJoinRequest(ctx context.Context, r tg.ChatJoinRequest)
}

// Cache is told about the bot's own standing, so answers stop at once.
type Cache interface {
	OnMyChatMember(u tg.ChatMemberUpdated)
}

// Switches is the owner's feature switches; *features.Service implements it.
type Switches interface {
	On(ctx context.Context, key string) bool
}

// Config is what the bot needs besides its dependencies.
type Config struct {
	Username string // the bot's @name, without @
	PanelURL string // hub jump link, "" when there is no panel
	// BusUp reports whether the bot can answer other bots right now.
	BusUp func() bool
	// Paired lists the @usernames of the bots connected to this one.
	Paired func(ctx context.Context) ([]string, error)
	Status *status.Collector
	// Words is what people who do not run the bot are told (nil: the default
	// wording).
	Words *botcopy.Copy
	// Features is the switches the panel writes. Required.
	Features Switches
	// Lang is the bot's language and catalogues. Required.
	Lang *kitlang.Bot
	// Users keeps the language an admin chose (nil: nobody chooses).
	Users kitlang.Users
	// Emoji keeps the custom emoji admins send; nil: it keeps none.
	Emoji *emojilib.Library
}

// Bot is one running member bot.
type Bot struct {
	tg    Telegram
	st    Store
	reg   Registry
	ev    Events
	cache Cache
	cfg   Config
	now   func() time.Time
	log   *slog.Logger
}

// New wires a bot. now and log may be nil.
func New(t Telegram, s Store, reg Registry, ev Events, cache Cache, cfg Config, now func() time.Time, log *slog.Logger) (*Bot, error) {
	if t == nil || s == nil || reg == nil || ev == nil || cache == nil || cfg.Features == nil || cfg.Lang == nil {
		return nil, errors.New("bot: telegram, store, registry, events, cache, features and a language are required")
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	if cfg.BusUp == nil {
		cfg.BusUp = func() bool { return false }
	}
	if cfg.Words == nil {
		cfg.Words = botcopy.Defaults()
	}
	cfg.Username = strings.TrimPrefix(cfg.Username, "@")
	return &Bot{tg: t, st: s, reg: reg, ev: ev, cache: cache, cfg: cfg, now: now, log: log}, nil
}

// Run polls until ctx ends. One update at a time, in order.
func (b *Bot) Run(ctx context.Context) {
	updateloop.Loop{Status: b.cfg.Status, Log: b.log, Handle: b.Handle,
		Poll: func(ctx context.Context, offset int64) ([]tg.Update, error) {
			return b.tg.GetUpdatesFor(ctx, offset, updateloop.Timeout, AllowedUpdates())
		},
	}.Run(ctx)
}

func (b *Bot) noteErr(err error) {
	if b.cfg.Status != nil {
		b.cfg.Status.Error(err)
	}
}

// Handle dispatches one update; exported for tests. A panic in one update
// never stops the loop.
func (b *Bot) Handle(ctx context.Context, u tg.Update) {
	updateloop.Guard(ctx, b.cfg.Status, b.log, u, func() { b.dispatch(ctx, u) })
}

func (b *Bot) dispatch(ctx context.Context, u tg.Update) {
	switch {
	case u.MyChatMember != nil:
		b.cache.OnMyChatMember(*u.MyChatMember)
		b.reg.OnMyChatMember(ctx, *u.MyChatMember)
	case u.ChatMember != nil:
		b.ev.OnChatMember(ctx, *u.ChatMember)
	case u.ChatJoinRequest != nil:
		b.ev.OnJoinRequest(ctx, *u.ChatJoinRequest)
	case u.Message != nil && u.Message.From != nil && u.Message.Chat.Type == "private":
		b.handleMessage(b.speaking(ctx, u.Message.From.ID), u.Message)
	case u.CallbackQuery != nil:
		b.handleCallback(b.speaking(ctx, u.CallbackQuery.From.ID), u.CallbackQuery)
	}
}
