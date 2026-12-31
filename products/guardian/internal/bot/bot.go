// Package bot is the guardian's update loop. A user opens a guardian link
// (t.me/<guardian>?start=<code>); the bot runs its checks (not banned, rate,
// optional "I am not a robot", forced-join channels) and then hands over a
// button to the target: a signed ticket for an uploader, a plain start link
// for any other bot. Admin work lives in the web panel; the bot only has
// /start, /help and /panel.
package bot

import (
	"cmp"
	"context"
	"errors"
	"github.com/mrjvadi/products/kit/plantype"
	"log/slog"
	"net/url"
	"strings"
	"time"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/admin"
	"github.com/mrjvadi/products/guardian/internal/botcopy"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/secretbox"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/kit/updateloop"
)

// Telegram is what the bot needs from the Bot API; *tg.Client implements it.
type Telegram interface {
	GetUpdates(ctx context.Context, offset int64, timeout time.Duration) ([]tg.Update, error)
	SendMessage(ctx context.Context, chatID int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error)
	EditMessageText(ctx context.Context, chatID, messageID int64, text string, kb *tg.InlineKeyboardMarkup) error
	AnswerCallbackQuery(ctx context.Context, id, text string, alert bool) error
	GetChatMember(ctx context.Context, chatID, userID int64) (tg.ChatMember, error)
	GetChat(ctx context.Context, ref string) (tg.Chat, error)
}

// Store is the part of the store the bot uses.
type Store interface {
	TouchUser(ctx context.Context, id int64) (store.User, error)
	SetVerified(ctx context.Context, id int64) error
	Admin(ctx context.Context, id int64) (admin.Admin, error)
	Admins(ctx context.Context) ([]admin.Admin, error)
	Settings(ctx context.Context) (map[string]string, error)
	SetSetting(ctx context.Context, key, value string) error
	Locks(ctx context.Context) ([]store.Lock, error)
	Resolve(ctx context.Context, code string) (store.Code, store.Target, error)
	TargetKey(ctx context.Context, box *secretbox.Box, id int64) (store.Target, guardv1.Key, error)
	Hit(ctx context.Context, id int64, sent bool) error
	Bump(ctx context.Context, kind, reason string, targetID int64, at time.Time) error
}

// Switches is the owner's feature switches; *features.Service implements it.
type Switches interface {
	Snapshot(ctx context.Context) features.Set
}

// Limiter counts requests per user per minute.
type Limiter interface {
	// Hit counts one request and returns how many this minute had, this one included.
	Hit(ctx context.Context, user int64, now time.Time) (int64, error)
}

// The callback data of the bot's buttons.
const (
	cbCheck   = "ck" // «عضو شدم» / try again
	cbRobot   = "rb"
	cbReport  = "rp" // the report of one run
	cbReports = "rl" // the list of the locks' reports
	cbLang    = "lg" // the language picker, and a choice in it
)

// Refusal reasons, as stored in the daily counters.
const (
	ReasonBanned       = "banned"
	ReasonRate         = "rate"
	ReasonUnknown      = "unknown"
	ReasonTargetOff    = "target_off"
	ReasonRobot        = "robot"
	ReasonJoin         = "join"
	ReasonUnverifiable = "unverifiable"
	ReasonInternal     = "internal"
)

// Config is what the bot needs besides its dependencies.
type Config struct {
	Username string // the bot's @name without @
	PanelURL string // hub jump link for /panel, "" when there is no panel
	Box      *secretbox.Box
	Limiter  Limiter
	Status   *status.Collector
	// Words is every text and button the bot says to people, with the owner's
	// changes. Required.
	Words *botcopy.Copy
	// Lang is the bot's language, shared with the panel and Words. Nil: read
	// from the store.
	Lang *kitlang.Bot
	// Users keeps what each user chose, while they may. Nil: nobody chooses.
	Users kitlang.Users
	// Members decides who is in a lock's chat: the owner's paired ممبر bot
	// first, the bot's own Telegram view second. Nil: the bot's own view alone.
	Members Members
	// BotID is the bot's own Telegram id, which the own view needs to tell
	// whether the bot is an admin of a chat.
	BotID int64
	// Ads is the ad buttons of the owner's paired promo bot. Nil: none.
	Ads promoplan.Source
	// Sightings is told who was shown which ad. Nil: nobody.
	Sightings Sighter
	// Reports keeps each lock's limits and report (kit/runreport); share it
	// with the panel. Nil: none are kept.
	Reports *forcejoin.Reports
	// Features is the switches the panel writes; share its Service. Nil: the
	// bot reads them from the store itself.
	Features Switches
	// Emoji keeps the custom emoji admins send; nil: it keeps none.
	Emoji *emojilib.Library
}

// Bot is one running guardian.
type Bot struct {
	tg  Telegram
	st  Store
	cfg Config
	now func() time.Time
	log *slog.Logger

	wall *forcejoin.Engine
}

// New wires a bot.
func New(t Telegram, s Store, cfg Config, now func() time.Time, log *slog.Logger) (*Bot, error) {
	if t == nil || s == nil || cfg.Limiter == nil || cfg.Words == nil {
		return nil, errors.New("bot: telegram, store, limiter and words are required")
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	cfg.Username = strings.TrimPrefix(cfg.Username, "@")
	if cfg.Members == nil {
		cfg.Members = ownMembers(t, cfg.BotID, now, log)
	}
	if cfg.Features == nil {
		sw, err := features.New(texts.Features(), s, log)
		if err != nil {
			return nil, err
		}
		cfg.Features = sw
	}
	if cfg.Lang == nil {
		l, err := botcopy.NewLang(context.Background(), s, kitlang.BotOptions{Log: log})
		if err != nil {
			return nil, err
		}
		cfg.Lang = l
	}
	b := &Bot{tg: t, st: s, cfg: cfg, now: now, log: log}
	engine := forcejoin.Config{PlanProvider: plantype.Shared().Plan, Members: cfg.Members, Chats: t, Now: now, Log: log, Unverifiable: b.lockBroken}
	if x := cfg.Reports; x != nil {
		engine.Observe = x.Observe
		x.Notify = b.TellLockAdmins
	}
	wall, err := forcejoin.New(engine)
	if err != nil {
		return nil, err
	}
	b.wall = wall
	return b, nil
}

// ── language ───────────────────────────────────────────────────────────────

// speaking is ctx in the language of user: their choice while users may
// choose, else the bot's.
func (b *Bot) speaking(ctx context.Context, on features.Set, user int64) context.Context {
	return kitlang.With(ctx, b.cfg.Lang.For(ctx, b.cfg.Users, b.mayChoose(on), user))
}

func (b *Bot) mayChoose(on features.Set) bool {
	return b.cfg.Users != nil && on.On(kitlang.UserFeature)
}

// words are the messages of the language of ctx that no owner edits.
func (b *Bot) words(ctx context.Context) kitlang.Printer { return b.cfg.Lang.Printer(ctx) }

// welcome sends or edits the welcome, with the language button while users may
// choose.
func (b *Bot) welcome(ctx context.Context, on features.Set, chat, edit int64) {
	kb := bottext.NewKeyboard(botcopy.ScreenWelcome)
	if b.mayChoose(on) && len(b.cfg.Lang.Allowed(ctx)) > 1 {
		kb.Row(bottext.Slot{Key: texts.KeyBtnLanguage, Button: btn(b.cfg.Words.Button(ctx, texts.KeyBtnLanguage), cbLang, "")})
	}
	b.say(ctx, chat, edit, texts.KeyWelcome, nil, b.cfg.Words.Markup(ctx, kb))
}

// languages sends or edits the picker; the current one is marked.
func (b *Bot) languages(ctx context.Context, chat, edit int64) {
	current := b.words(ctx).Lang.Code
	kb := bottext.NewKeyboard("language")
	for _, l := range b.cfg.Lang.Allowed(ctx) {
		name := l.Name
		if l.Code == current {
			name = "✅ " + name
		}
		kb.Row(bottext.Slot{Button: btn(name, cbLang+":"+l.Code, "")})
	}
	b.say(ctx, chat, edit, texts.KeyLanguage, nil, b.cfg.Words.Markup(ctx, kb))
}

// langPress opens the picker (no code) or stores a choice.
func (b *Bot) langPress(ctx context.Context, on features.Set, q *tg.CallbackQuery, code string) {
	chat, user, msg := q.Message.Chat.ID, q.From.ID, q.Message.MessageID
	if !b.mayChoose(on) { // an old button
		b.toast(ctx, chat, q.ID, texts.KeyFeatureOff)
		b.welcome(ctx, on, chat, msg)
		return
	}
	_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
	if code == "" {
		b.languages(ctx, chat, msg)
		return
	}
	switch err := b.choose(ctx, on, user, code); {
	case errors.Is(err, kitlang.ErrUnknown): // no longer allowed
		b.languages(ctx, chat, msg)
	case err != nil:
		b.log.Warn("choose language", "err", err)
		b.noteErr(err)
		b.say(ctx, chat, msg, texts.KeyTryLater, nil, nil)
	default:
		b.welcome(kitlang.With(ctx, code), on, chat, msg)
	}
}

// Run polls until ctx ends. One update at a time, in order.
func (b *Bot) Run(ctx context.Context) {
	go b.watchCommands(ctx)
	updateloop.Loop{Status: b.cfg.Status, Log: b.log, Handle: b.Handle, Poll: b.poll}.Run(ctx)
}

// poll asks for updates; a Telegram that can name the kinds is asked for all
// the bot handles.
func (b *Bot) poll(ctx context.Context, offset int64) ([]tg.Update, error) {
	type named interface {
		GetUpdatesFor(ctx context.Context, offset int64, timeout time.Duration, allowed []string) ([]tg.Update, error)
	}
	if n, ok := b.tg.(named); ok {
		return n.GetUpdatesFor(ctx, offset, updateloop.Timeout, updateKinds())
	}
	return b.tg.GetUpdates(ctx, offset, updateloop.Timeout)
}

func (b *Bot) sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// Handle dispatches one update; exported for tests. A panic in one update
// never stops the loop.
func (b *Bot) Handle(ctx context.Context, u tg.Update) {
	updateloop.Guard(ctx, b.cfg.Status, b.log, u, func() { b.dispatch(ctx, u) })
}

func (b *Bot) dispatch(ctx context.Context, u tg.Update) {
	switch {
	case u.Message != nil && u.Message.From != nil && u.Message.Chat.Type == "private":
		b.handleMessage(ctx, u.Message)
	case u.CallbackQuery != nil:
		b.handleCallback(ctx, u.CallbackQuery)
	case u.MyChatMember != nil:
		b.handleMyChat(ctx, u.MyChatMember)
	case u.ChatMember != nil:
		b.handleChatMember(ctx, u.ChatMember)
	}
}

// ── words ──────────────────────────────────────────────────────────────────

// checks are the owner's switches and numbers.
func (b *Bot) checks(ctx context.Context) texts.Set {
	m, err := b.st.Settings(ctx)
	if err != nil {
		b.log.Warn("read settings", "err", err)
		b.noteErr(err)
		return texts.Set{}
	}
	return texts.Set(m)
}

func (b *Bot) noteErr(err error) {
	if b.cfg.Status != nil {
		b.cfg.Status.Error(err)
	}
}

// say sends or edits the text of key, falling back to the default wording when
// Telegram refuses the owner's.
// say reports whether the message was delivered. A message sent with no
// keyboard still carries the owner's own buttons.
func (b *Bot) say(ctx context.Context, chat, edit int64, key string, vals bottext.Values, kb *tg.InlineKeyboardMarkup) bool {
	if kb == nil {
		kb = b.cfg.Words.Extra(ctx, key)
	}
	err := b.cfg.Words.Say(ctx, chat, key, vals, func(text string) error { return b.deliver(ctx, chat, edit, text, kb) })
	if err != nil {
		b.log.Info("send", "chat", chat, "err", err)
	}
	return err == nil
}

// deliver edits the message a press came from, or sends a new one when there is
// none or it is too old to edit.
func (b *Bot) deliver(ctx context.Context, chat, edit int64, text string, kb *tg.InlineKeyboardMarkup) error {
	if edit != 0 {
		err := b.tg.EditMessageText(ctx, chat, edit, text, kb)
		var api *tg.APIError
		if err == nil || errors.As(err, &api) && strings.Contains(api.Description, "not modified") {
			return nil
		}
	}
	_, err := b.tg.SendMessage(ctx, chat, text, kb)
	return err
}

// keyboard is the declared keyboard of a screen; every button on it runs data.
func (b *Bot) keyboard(ctx context.Context, screen, data, style string) *tg.InlineKeyboardMarkup {
	return b.cfg.Words.Inline(ctx, screen, func(bottext.Button) tg.InlineKeyboardButton { return btn("", data, style) })
}

// bump counts one event, unless the owner switched statistics off.
func (b *Bot) bump(ctx context.Context, on features.Set, kind, reason string, target int64) {
	if !on.On(texts.FeatureStats) {
		return
	}
	if err := b.st.Bump(ctx, kind, reason, target, b.now()); err != nil {
		b.log.Warn("stats", "err", err)
	}
}

func (b *Bot) refuse(ctx context.Context, on features.Set, reason string, target int64) {
	b.bump(ctx, on, store.KindRefused, reason, target)
}

func (b *Bot) hit(ctx context.Context, on features.Set, code int64, sent bool) {
	if !on.On(texts.FeatureStats) {
		return
	}
	if err := b.st.Hit(ctx, code, sent); err != nil {
		b.log.Warn("hit", "err", err)
	}
}

// toast answers a press with the words of key, as plain text.
func (b *Bot) toast(ctx context.Context, chat int64, callback, key string) {
	err := b.cfg.Words.Say(ctx, chat, key, nil, func(text string) error {
		return b.tg.AnswerCallbackQuery(ctx, callback, kitcopy.Toast(text), false)
	})
	if err != nil {
		b.log.Info("toast", "chat", chat, "err", err)
	}
}

func btn(text, data, style string) tg.InlineKeyboardButton {
	return tg.InlineKeyboardButton{Text: text, CallbackData: data, Style: style}
}

// ── messages ───────────────────────────────────────────────────────────────

func (b *Bot) handleMessage(ctx context.Context, m *tg.Message) {
	chat, user := m.Chat.ID, m.From.ID
	text := strings.TrimSpace(m.Text)
	u, err := b.st.TouchUser(ctx, user)
	if err != nil {
		b.log.Warn("touch user", "user", user, "err", err)
		b.noteErr(err)
	}
	ctx = botcopy.WithUser(ctx, m.From.FirstName, m.From.Username)
	on := b.cfg.Features.Snapshot(ctx)
	ctx = b.speaking(ctx, on, user)
	if u.Banned && on.Own(texts.FeatureBans) {
		b.say(ctx, chat, 0, texts.KeyBanned, nil, nil)
		return
	}
	b.keepEmoji(ctx, m)
	cmd, arg := splitCommand(text)
	if b.askedReport(ctx, on, chat, user, cmd, arg, text) {
		return
	}
	b.command(ctx, on, u, chat, user, cmd, arg)
}

// command answers a private message by its command ("" for any other text).
func (b *Bot) command(ctx context.Context, on features.Set, u store.User, chat, user int64, cmd, arg string) {
	switch cmd {
	case "panel":
		b.panel(ctx, on, chat, user)
		return
	}
	switch {
	case !on.On(texts.FeatureBot):
		b.say(ctx, chat, 0, texts.KeyPaused, nil, nil)
	case cmd == "start" && arg != "":
		b.open(ctx, b.checks(ctx), u, chat, user, 0, arg, true, false)
	case cmd == "help":
		b.sayIf(ctx, on, texts.FeatureHelp, chat, texts.KeyHelp)
	case cmd == "lang":
		if b.mayChoose(on) {
			b.languages(ctx, chat, 0)
			return
		}
		b.say(ctx, chat, 0, texts.KeyFeatureOff, nil, nil)
	case on.On(texts.FeatureWelcome):
		b.welcome(ctx, on, chat, 0)
	default:
		b.say(ctx, chat, 0, texts.KeyFeatureOff, nil, nil)
	}
}

// sayIf says key, or that the part is switched off.
func (b *Bot) sayIf(ctx context.Context, on features.Set, feature string, chat int64, key string) {
	if !on.On(feature) {
		key = texts.KeyFeatureOff
	}
	b.say(ctx, chat, 0, key, nil, nil)
}

func splitCommand(text string) (cmd, arg string) {
	if !strings.HasPrefix(text, "/") {
		return "", ""
	}
	f := strings.Fields(text)
	cmd = strings.ToLower(strings.TrimPrefix(f[0], "/"))
	if i := strings.IndexByte(cmd, '@'); i >= 0 {
		cmd = cmd[:i]
	}
	if len(f) > 1 {
		arg = f[1]
	}
	return cmd, arg
}

// panel gives an admin the web panel link; everyone else gets the welcome, as
// for any unknown command (a refusal would say the command exists).
func (b *Bot) panel(ctx context.Context, on features.Set, chat, user int64) {
	a, err := b.st.Admin(ctx, user)
	if err != nil {
		b.say(ctx, chat, 0, texts.KeyWelcome, nil, nil)
		return
	}
	if b.cfg.PanelURL == "" {
		if _, err := b.tg.SendMessage(ctx, chat, b.words(ctx).T("admin.panel_off"), nil); err != nil {
			b.log.Info("send panel", "err", err)
		}
		return
	}
	rows := [][]tg.InlineKeyboardButton{{{Text: b.words(ctx).T("admin.open_panel"), URL: b.cfg.PanelURL, Style: "primary"}}}
	if b.seesReports(on, a) {
		rows = append(rows, []tg.InlineKeyboardButton{btn(b.words(ctx).T("admin.reports"), cbReports, "")})
	}
	_, err = b.tg.SendMessage(ctx, chat, b.words(ctx).T("admin.panel"),
		&tg.InlineKeyboardMarkup{InlineKeyboard: rows})
	if err != nil {
		b.log.Info("send panel", "err", err)
	}
}

// ── callbacks ──────────────────────────────────────────────────────────────

func (b *Bot) handleCallback(ctx context.Context, q *tg.CallbackQuery) {
	if q.Message == nil {
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
		return
	}
	chat, user, msg := q.Message.Chat.ID, q.From.ID, q.Message.MessageID
	kind, payload, _ := strings.Cut(q.Data, ":")
	u, err := b.st.TouchUser(ctx, user)
	if err != nil {
		b.log.Warn("touch user", "user", user, "err", err)
		b.noteErr(err)
	}
	ctx = botcopy.WithUser(ctx, q.From.FirstName, q.From.Username)
	on := b.cfg.Features.Snapshot(ctx)
	ctx = b.speaking(ctx, on, user)
	if u.Banned && on.Own(texts.FeatureBans) {
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
		b.say(ctx, chat, msg, texts.KeyBanned, nil, nil)
		return
	}
	switch {
	case kind == cbReport || kind == cbReports:
		b.reportPress(ctx, on, q, kind, payload)
		return
	case !on.On(texts.FeatureBot):
		b.toast(ctx, chat, q.ID, texts.KeyPaused)
		b.say(ctx, chat, msg, texts.KeyPaused, nil, nil)
		return
	}
	switch kind {
	case strings.TrimSuffix(bottext.CallbackPrefix, ":"):
		b.ownPress(ctx, on, u, q)
	case cbLang:
		b.langPress(ctx, on, q, payload)
	case cbCheck: // run the checks again
		toast := b.open(ctx, b.checks(ctx), u, chat, user, msg, payload, false, true)
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, toast, false)
	case cbRobot:
		if !on.On(texts.FeatureRobot) { // an old button
			b.toast(ctx, chat, q.ID, texts.KeyFeatureOff)
			b.open(ctx, b.checks(ctx), u, chat, user, msg, payload, false, false)
			return
		}
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
		if err := b.st.SetVerified(ctx, user); err != nil {
			b.log.Warn("set verified", "err", err)
			b.noteErr(err)
			b.say(ctx, chat, msg, texts.KeyTryLater, nil, nil)
			return
		}
		u.Verified = true
		b.open(ctx, b.checks(ctx), u, chat, user, msg, payload, false, false)
	default:
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
	}
}

// ── the flow ───────────────────────────────────────────────────────────────

// open runs the checks for guardian code code. first is true for the link
// opened from the channel (it counts as "entered"; a re-check does not), again
// a press of «عضو شدم» or a retry. It returns what to answer such a press with.
func (b *Bot) open(ctx context.Context, tx texts.Set, u store.User, chat, user, edit int64, code string, first, again bool) string {
	on := b.cfg.Features.Snapshot(ctx)
	c, t, err := b.st.Resolve(ctx, code)
	switch {
	case errors.Is(err, store.ErrNotFound):
		if first {
			b.bump(ctx, on, store.KindEntered, "", 0)
		}
		b.refuse(ctx, on, ReasonUnknown, 0)
		b.say(ctx, chat, edit, texts.KeyUnknown, nil, nil)
		return ""
	case err != nil:
		b.log.Error("resolve", "err", err)
		b.noteErr(err)
		b.refuse(ctx, on, ReasonInternal, 0)
		b.say(ctx, chat, edit, texts.KeyTryLater, nil, nil)
		return ""
	}
	if first {
		b.bump(ctx, on, store.KindEntered, "", t.ID)
		b.hit(ctx, on, c.ID, false)
	}
	retry := cbCheck + ":" + c.Code

	// 1. rate (counted on the first open and on every re-check: a re-check
	// is a request too)
	if limit := tx.Int(texts.KeyRatePerMin); limit > 0 {
		n, err := b.cfg.Limiter.Hit(ctx, user, b.now())
		if err != nil {
			b.log.Warn("rate limiter", "err", err) // fail open: a counter outage must not lock everybody out
		} else if n > int64(limit) {
			b.refuse(ctx, on, ReasonRate, t.ID)
			b.say(ctx, chat, edit, texts.KeyRate, nil, b.keyboard(ctx, botcopy.ScreenRate, retry, ""))
			return ""
		}
	}
	// 2. the target must be usable
	links := texts.FeatureLinksExternal
	if t.Kind == store.TargetUploader {
		links = texts.FeatureLinksUploader
	}
	if !t.Enabled || !t.Connected() || !on.On(links) {
		b.refuse(ctx, on, ReasonTargetOff, t.ID)
		b.say(ctx, chat, edit, texts.KeyUnavailable, nil, nil)
		return ""
	}
	// 3. robot check
	if on.On(texts.FeatureRobot) && !u.Verified {
		b.refuse(ctx, on, ReasonRobot, t.ID)
		b.say(ctx, chat, edit, texts.KeyRobot, nil, b.keyboard(ctx, botcopy.ScreenRobot, cbRobot+":"+c.Code, "primary"))
		return ""
	}
	// 4. forced-join channels. Membership is checked in exactly one place per
	// target (SPEC section 7): here by default, or in the uploader, which then
	// shows its own locks and this bot goes straight to the button.
	var wall forcejoin.Result
	if !(t.Kind == store.TargetUploader && t.Membership == store.MembershipUploader) {
		var items []forcejoin.Item
		if items, err = b.wallItems(ctx, on, tx); err == nil {
			wall = b.wall.Check(ctx, user, items, forcejoin.CheckOptions{Warn: on.On(texts.FeatureLockWarnings)})
		}
	}
	if err != nil {
		b.log.Error("locks", "err", err)
		b.noteErr(err)
		b.refuse(ctx, on, ReasonInternal, t.ID)
		b.say(ctx, chat, edit, texts.KeyTryLater, nil, b.keyboard(ctx, botcopy.ScreenTryLater, retry, ""))
		return ""
	}
	if len(wall.Missing) > 0 {
		b.refuse(ctx, on, ReasonJoin, t.ID)
		kb := b.joinWall(ctx, wall, retry)
		key, screen, vals := texts.KeyJoin, botcopy.ScreenJoin, bottext.Values(nil)
		var toast string
		if again {
			vals = bottext.Values{"channels": b.stillMissing(ctx, wall, kb)}
			toast = kitcopy.Toast(b.words(ctx).T("join.toast", kitlang.V{"channels": vals["channels"]}))
			// An owner who reworded the join message keeps theirs until they
			// word this one too.
			if b.custom(ctx, chat, texts.KeyJoinMissing, vals) || !b.custom(ctx, chat, texts.KeyJoin, nil) {
				key, screen = texts.KeyJoinMissing, "join_missing"
			}
		}
		if b.say(ctx, chat, edit, key, vals, b.wallKeyboard(ctx, screen, retry, kb)) {
			b.saw(ctx, on, tx, user, kb)
		}
		return toast
	}
	if len(wall.Unknown) > 0 {
		// We could not tell. Telling someone to join a channel they may
		// already be in is wrong; letting them through unchecked would be a
		// hole. Say so and offer a retry (the uploader's policy).
		b.refuse(ctx, on, ReasonUnverifiable, t.ID)
		b.say(ctx, chat, edit, texts.KeyCannotCheck, nil, b.keyboard(ctx, botcopy.ScreenCannotCheck, retry, ""))
		return ""
	}
	// 5. the way on
	link, err := b.destination(ctx, tx, t, c, user)
	if err != nil {
		b.log.Error("destination", "target", t.ID, "err", errSafe(err))
		b.noteErr(err)
		b.refuse(ctx, on, ReasonInternal, t.ID)
		b.say(ctx, chat, edit, texts.KeyTryLater, nil, b.keyboard(ctx, botcopy.ScreenTryLater, retry, ""))
		return ""
	}
	b.bump(ctx, on, store.KindSent, "", t.ID)
	b.hit(ctx, on, c.ID, true)
	arranged := bottext.NewKeyboard(botcopy.ScreenReady)
	arranged.Row(bottext.Slot{Key: texts.KeyBtnGet,
		Button: tg.InlineKeyboardButton{Text: b.cfg.Words.Button(ctx, texts.KeyBtnGet), URL: link, Style: "primary"}})
	for _, o := range wall.Offered { // ads are shown after the way on, never in front of it
		arranged.Row(bottext.Slot{Button: tg.InlineKeyboardButton{Text: o.Title, URL: o.URL, Style: o.Style}})
	}
	title := cmp.Or(strings.Join(strings.Fields(c.Title), " "), b.words(ctx).T("title.fallback"))
	ready := b.cfg.Words.Markup(ctx, arranged)
	if b.say(ctx, chat, edit, texts.KeyReady, bottext.Values{"title": title}, ready) {
		b.saw(ctx, on, tx, user, ready)
	}
	return ""
}

// custom reports whether the owner worded key in the language of ctx.
func (b *Bot) custom(ctx context.Context, chat int64, key string, vals bottext.Values) bool {
	r, err := b.cfg.Words.Render(ctx, key, b.cfg.Words.Values(ctx, chat, vals))
	return err == nil && r.Custom
}

// stillMissing names the chats of the wall the user has yet to join, as the
// buttons name them; more than three, or one without a name, is "all of them".
func (b *Bot) stillMissing(ctx context.Context, wall forcejoin.Result, kb *tg.InlineKeyboardMarkup) string {
	p := b.words(ctx)
	unnamed := b.cfg.Words.Button(ctx, texts.KeyBtnJoinDef)
	var names []string
	for i := range min(len(wall.Missing), len(kb.InlineKeyboard)-1) {
		label := kb.InlineKeyboard[i][0].Text
		if label == unnamed {
			return p.T("join.all")
		}
		names = append(names, p.T("join.name", kitlang.V{"name": strings.TrimPrefix(label, linkMark)}))
	}
	if len(names) == 0 || len(names) > 3 {
		return p.T("join.all")
	}
	return strings.Join(names, p.T("join.and"))
}

// errSafe keeps a key-bearing error text out of the log: only the kind of
// failure is logged.
func errSafe(err error) string {
	switch {
	case errors.Is(err, secretbox.ErrNoKey):
		return "no encryption key configured"
	case errors.Is(err, guardv1.ErrSlugTooLong):
		return "code too long for a ticket"
	}
	return "could not build the link"
}

// destination is the t.me link the button opens.
func (b *Bot) destination(ctx context.Context, tx texts.Set, t store.Target, c store.Code, user int64) (string, error) {
	if t.Kind == store.TargetExternal {
		return BotLink(t.BotUsername, c.Slug), nil
	}
	tt, key, err := b.st.TargetKey(ctx, b.cfg.Box, t.ID)
	if err != nil {
		return "", err
	}
	ttl := time.Duration(tx.Int(texts.KeyTicketMin)) * time.Minute
	ticket, err := guardv1.Sign(key, guardv1.Claims{KeyID: tt.KeyID, Expires: b.now().Add(ttl), UserID: user, Target: tt.BotUsername, Slug: c.Slug})
	if err != nil {
		return "", err
	}
	return BotLink(t.BotUsername, ticket), nil
}

// BotLink is https://t.me/<bot>?start=<param>, or the plain bot link.
func BotLink(bot, param string) string {
	if param == "" {
		return "https://t.me/" + bot
	}
	return "https://t.me/" + bot + "?start=" + url.QueryEscape(param)
}

// ── locks ──────────────────────────────────────────────────────────────────
