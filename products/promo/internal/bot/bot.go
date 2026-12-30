// Package bot is the promo bot's update loop: a compact private admin bot.
// It lists, makes, pauses and ends join-button ads through a few inline
// screens and a four-step wizard; everything detailed lives in the web panel.
// Anyone who is not an admin of this bot gets one polite line and nothing
// else.
package bot

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/emojilib"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/kit/updateloop"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/fleet"
	"github.com/mrjvadi/products/promo/internal/members"
	"github.com/mrjvadi/products/promo/internal/store"
)

// AllowedUpdates is what the bot asks Telegram for. chat_member and
// chat_join_request arrive only when named here.
func AllowedUpdates() []string {
	return []string{"message", "callback_query"}
}

// allowed adds what the banner side needs: the bot's own standing in chats
// and the posts of the channels it serves.
func (b *Bot) allowed() []string {
	if b.cfg.Banners == nil {
		return AllowedUpdates()
	}
	return append(AllowedUpdates(), tg.UpdateMyChatMember, tg.UpdateChannelPost)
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
	Ad(ctx context.Context, id int32) (ads.Ad, error)
	Ads(ctx context.Context, states ...ads.State) ([]ads.Ad, error)
	CreateAd(ctx context.Context, spec ads.Spec, by int64) (ads.Ad, error)
	ChangeState(ctx context.Context, id int32, version int64, act ads.Action, nowMs int64) (ads.Ad, error)
	Tags(ctx context.Context) ([]store.Tag, error)
	AdJoinTotals(ctx context.Context) (map[int32]int, error)
	JoinSeries(ctx context.Context, days int, now time.Time) ([]store.DayJoins, error)
}

// Members lists the channels of the paired ممبرها.
type Members interface {
	Channels(ctx context.Context) (members.Listing, error)
}

// Fleet counts the connected bots.
type Fleet interface {
	Bots(ctx context.Context) ([]fleet.Bot, error)
}

// Config is what the bot needs besides its dependencies.
type Config struct {
	Username string // the bot's @name, without @
	PanelURL string // hub jump link, "" when there is no panel
	// BusUp reports whether the bot can serve other bots right now.
	BusUp  func() bool
	Status *status.Collector
	// Lang is the bot's language and catalogues; nil: Persian only.
	Lang *kitlang.Bot
	// Users keeps the language an admin chose; nil: nobody chooses.
	Users kitlang.Users
	// Words is what people who do not run the bot are told (nil: the default
	// wording).
	Words *botcopy.Copy
	// Drafts keeps the «دکمهٔ تازه» wizard's unfinished ads. Redis in
	// production, so a restart loses nothing; nil keeps them in this process's
	// memory (an instance without Redis, tests).
	Drafts botkit.Store
	// Banners switches the banner side on; nil keeps the bot to join buttons.
	Banners *Banners
	// Features is the owner's switches (nil: everything is on).
	Features Switches
	// Reports reads the reports with an ID; nil: there are none.
	Reports Reports
	// Emoji keeps the custom emoji admins send; nil: it keeps none.
	Emoji *emojilib.Library
}

// Switches is the owner's feature switches; *features.Service implements it.
type Switches interface {
	On(ctx context.Context, key string) bool
}

func (b *Bot) on(ctx context.Context, key string) bool {
	return b.cfg.Features == nil || b.cfg.Features.On(ctx, key)
}

// Bot is one running member bot.
type Bot struct {
	tg     Telegram
	st     Store
	peers  Members
	fleet  Fleet
	drafts *drafts
	cfg    Config
	now    func() time.Time
	log    *slog.Logger
	// lookups bounds report lookups per person.
	lookups *runreport.Limiter
}

// New wires a bot. now and log may be nil.
func New(t Telegram, s Store, m Members, f Fleet, cfg Config, now func() time.Time, log *slog.Logger) (*Bot, error) {
	if t == nil || s == nil || m == nil || f == nil {
		return nil, errors.New("bot: telegram, store, members and fleet are required")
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
	if cfg.Drafts == nil {
		cfg.Drafts = botkit.NewMemStore(now)
	}
	if cfg.Lang == nil {
		l, err := botcopy.NewLang(context.Background(), botcopy.NoSettings{}, kitlang.BotOptions{Log: log})
		if err != nil {
			return nil, err
		}
		cfg.Lang = l
	}
	if cfg.Words == nil {
		cfg.Words = botcopy.Defaults()
	}
	cfg.Username = strings.TrimPrefix(cfg.Username, "@")
	return &Bot{tg: t, st: s, peers: m, fleet: f, drafts: newDrafts(cfg.Drafts, log), cfg: cfg, now: now, log: log,
		lookups: runreport.NewLimiter(lookupsPerMinute, now)}, nil
}

// Run polls until ctx ends. One update at a time, in order.
func (b *Bot) Run(ctx context.Context) {
	updateloop.Loop{Status: b.cfg.Status, Log: b.log, Handle: b.Handle, Poll: b.poll}.Run(ctx)
}

// poll asks only for the kinds of update the bot handles.
func (b *Bot) poll(ctx context.Context, offset int64) ([]tg.Update, error) {
	return b.tg.GetUpdatesFor(ctx, offset, updateloop.Timeout, b.allowed())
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
	case u.MyChatMember != nil && b.cfg.Banners != nil:
		b.cfg.Banners.Channels.OnMyChatMember(ctx, *u.MyChatMember)
	case u.ChannelPost != nil && b.cfg.Banners != nil:
		b.cfg.Banners.Posts.OnChannelPost(ctx, *u.ChannelPost)
	case u.Message != nil && u.Message.From != nil && u.Message.Chat.Type == "private":
		b.handleMessage(b.speaking(ctx, u.Message.From.ID), u.Message)
	case u.CallbackQuery != nil:
		b.handleCallback(b.speaking(ctx, u.CallbackQuery.From.ID), u.CallbackQuery)
	}
}
