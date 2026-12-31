// Package bot is the update loop: it turns Telegram messages into calls on the
// engine and the engine's verdicts into messages back.
//
// It contains no decisions about who gets what. Those are in gate. What is
// here is the collecting of evidence (asking Telegram and the member-bot who
// is in which chat, asking the store how many times someone has downloaded)
// and the rendering of verdicts (a join keyboard, a password prompt, a file).
// The split is what lets the decision be tested without a bot and the bot be
// tested without a decision (UP-07).
package bot

import (
	"context"
	"errors"
	"fmt"
	"github.com/mrjvadi/platform-sdk-go/textkeys"
	"html"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	guardv1 "github.com/mrjvadi/platform-contracts/guard/v1"
	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/emojilib"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/member"
	"github.com/mrjvadi/products/uploader/internal/postimport"

	"github.com/mrjvadi/products/kit/forcejoin"
	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/kit/paymsg"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/status"
	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/sponsor"
	"github.com/mrjvadi/products/uploader/internal/switches"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Sponsored is what the bot needs from the sponsor client.
type Sponsored interface {
	ChatIDs() []int64
	Lookup(chatID int64) (sponsor.Slot, bool)
	Sold() []sponsor.Slot
	Offered() int
	SetOffered(n int) error
}

// Bot is one running instance.
type Bot struct {
	emoji *emojilib.Library
	// reports keeps each lock's run; nil: none.
	reports     *forcejoin.Reports
	albums      paymsg.Albums // albums that already had their receipt or question
	seriesTick  int           // sweepSeries passes, to look for new episodes every sixth
	archive     SharedArchive
	keys        *textkeys.Client
	words       *botcopy.Copy
	tg          Telegram
	store       Store
	sponsored   Sponsored
	member      member.Checker
	members     Members
	ads         promoplan.Source
	sightings   Sighter
	views       ViewSource
	fingerprint string
	panelURL    string
	username    string // the bot's @name without the @, for deep links
	now         func() time.Time
	log         *slog.Logger

	// state is per-user conversation state: what the bot is waiting for
	// from them. Redis in production (G-21), memory in tests.
	state State

	// replay holds guardian ticket nonces and grants (guardian.go).
	replay Replay

	// botID is the bot's own user id; importer is made on first use and owned
	// by the RunIntake goroutine.
	botID    int64
	importer *postimport.Engine

	// status is where the bot reports how it is doing. Optional.
	status *status.Collector
	report Reporter
	inst   string
}

// Config is what the bot needs that is not a dependency.
type Config struct {
	SharedArchive SharedArchive
	// Emoji keeps the custom emoji admins send; nil: it keeps none.
	Emoji *emojilib.Library
	// Reports keeps each lock's run (kit/runreport); nil: none.
	Reports *forcejoin.Reports
	// TextKeys fills {{service.key}} placeholders into owner-written texts
	// (nil: texts go out as written).
	TextKeys *textkeys.Client
	// Words are the bot's texts; nil builds them over the store, shared with
	// nothing. BotName is then {bot_name}.
	Words   *botcopy.Copy
	BotName string
	// TokenFingerprint identifies the token the bot runs with, for the
	// file_id check (UP-05).
	TokenFingerprint string

	// PanelURL is where /panel sends an admin: the hub's jump link for this
	// instance, or "" when there is no web panel. It is a plain link, not a
	// login — the hub does its own login (panel/v1).
	PanelURL string

	// BotUsername is the bot's @name (without the @), for the t.me deep links
	// the authoring commands show. Empty: no link is shown.
	BotUsername string

	// State holds conversation state; nil means in memory (tests only).
	State State

	// Replay holds guardian ticket nonces and grants; nil means in memory.
	Replay Replay

	// Status receives in-flight counts, rate limits and errors; nil is fine.
	Status *status.Collector

	// Reporter tells the platform what a membership check found
	// (sponsor/v1 MembershipEvent), so a renter is paid for the people
	// their bot sends into sponsors' chats. Instance names this bot in
	// those events. Nil means nobody is told (tests).
	Reporter Reporter
	Instance string

	// Members decides membership of the renter's own chats (the platform's
	// sponsored chats go through the member checker). Nil: the bot's own view
	// alone, which BotID needs to tell whether the bot is an admin of a chat.
	Members Members
	BotID   int64

	// Ads is the ad buttons of the paired promo bot; nil shows none.
	Ads promoplan.Source
	// Sightings is told who was shown an ad button; nil reports nothing.
	Sightings Sighter

	// Views is where banner ads come from; nil shows none.
	Views ViewSource
}

// Reporter publishes an event, best effort.
type Reporter interface {
	Publish(ctx context.Context, subject string, payload any) error
}

// New wires a bot.
func New(t Telegram, s Store, sp Sponsored, m member.Checker, cfg Config, now func() time.Time, log *slog.Logger) (*Bot, error) {
	switch {
	case t == nil || s == nil || sp == nil || m == nil:
		return nil, fmt.Errorf("bot: telegram, store, sponsor and member checker are all required")
	case len(cfg.TokenFingerprint) != 16:
		return nil, fmt.Errorf("bot: a token fingerprint is required")
	}
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.Default()
	}
	st := cfg.State
	if st == nil {
		st = NewMemoryState(now)
	}
	rp := cfg.Replay
	if rp == nil {
		rp = NewMemoryReplay(now)
	}
	ms := cfg.Members
	if ms == nil {
		ms = ownMembers(t, cfg.BotID, now, log)
	}
	words := cfg.Words
	if words == nil {
		o := botcopy.Options{Log: log, BotName: cfg.BotName, Now: now}
		if r, ok := s.(switches.Reader); ok {
			o.OwnButtons = switches.OwnButtons(r, log)
		}
		if cfg.TextKeys != nil {
			o.Keys = cfg.TextKeys
		}
		var err error
		if words, err = botcopy.New(s, o); err != nil {
			return nil, err
		}
	}
	b := &Bot{emoji: cfg.Emoji, reports: cfg.Reports, botID: cfg.BotID, words: words, members: ms, ads: cfg.Ads, sightings: cfg.Sightings, views: cfg.Views, replay: rp, archive: cfg.SharedArchive, keys: cfg.TextKeys, tg: t, store: s, sponsored: sp, member: m, fingerprint: cfg.TokenFingerprint, panelURL: cfg.PanelURL, username: strings.TrimPrefix(cfg.BotUsername, "@"),
		now: now, log: log, state: st, status: cfg.Status, report: cfg.Reporter, inst: cfg.Instance}
	if x := cfg.Reports; x != nil {
		x.Notify = func(ctx context.Context, say forcejoin.Notice) {
			b.notifyAdmins(ctx, say(kitlang.Kit().Printer(kitlang.Default)), admin.ManageSettings)
		}
	}
	return b, nil
}

// ── the loop ───────────────────────────────────────────────────────────────

// Run polls until ctx ends.
//
// One update at a time, in order. Telegram delivers a user's messages in
// order, and a bot that handled them concurrently could answer a password
// before the prompt for it. Throughput is not the constraint on a bot that
// serves one renter's audience; correctness of a conversation is.
func (b *Bot) Run(ctx context.Context) {
	// The slash-command menus (default and one per admin) are set once, off
	// the polling path: a slow or failing setMyCommands must not delay the
	// first update.
	go b.SyncCommands(ctx)
	var offset int64
	for {
		if ctx.Err() != nil {
			return
		}
		updates, err := b.poll(ctx, offset)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			var apiErr *tg.APIError
			if errors.As(err, &apiErr) && apiErr.IsTooManyRequests() {
				b.limited(ctx, apiErr.RetryAfter)
				b.sleep(ctx, apiErr.RetryAfter)
				continue
			}
			b.log.Warn("getUpdates", "err", err)
			b.noteError(err)
			b.sleep(ctx, 3*time.Second)
			continue
		}
		for _, u := range updates {
			offset = u.UpdateID + 1
			b.Handle(ctx, u)
		}
	}
}

// poll long-polls for the update kinds the bot handles: the default three,
// plus whatever registered UpdateHandlers asked for. A Telegram that cannot
// take a list (a fake) gets plain GetUpdates.
func (b *Bot) poll(ctx context.Context, offset int64) ([]tg.Update, error) {
	if want := allowedUpdates(); len(want) > len(tg.DefaultUpdates) {
		if u, ok := b.tg.(UpdatesFor); ok {
			return u.GetUpdatesFor(ctx, offset, 30*time.Second, want)
		}
	}
	return b.tg.GetUpdates(ctx, offset, 30*time.Second)
}

// RunAutoDelete keeps the anti-filter promise: deliveries whose time has come
// are deleted from the user's chat. It is a loop over a table, not a timer in
// memory, so a restart forgets nothing.
func (b *Bot) RunAutoDelete(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 10 * time.Second
	}
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		b.sweepDeletes(ctx)
		b.sweepBroadcastDeletes(ctx)
		b.sweepSeries(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (b *Bot) sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// Handle dispatches one update. Exported so tests can feed updates directly.
func (b *Bot) Handle(ctx context.Context, u tg.Update) {
	if b.status != nil {
		defer b.status.Begin(ctx)()
	}
	defer func() {
		if r := recover(); r != nil {
			// One bad update must not stop the loop. Log and move on; the
			// offset has already advanced past it.
			b.log.Error("panic handling update", "update", u.UpdateID, "panic", r)
		}
	}()
	switch {
	case u.Message != nil && u.Message.From != nil:
		ctx = botcopy.WithUser(ctx, u.Message.From.FirstName, u.Message.From.Username)
		b.handleMessage(ctx, u.Message)
	case u.CallbackQuery != nil:
		ctx = botcopy.WithUser(ctx, u.CallbackQuery.From.FirstName, u.CallbackQuery.From.Username)
		b.handleCallback(ctx, u.CallbackQuery)
	case u.InlineQuery != nil:
		b.handleInline(ctx, u.InlineQuery)
	default:
		b.runUpdateHandlers(ctx, u)
	}
}

// ── messages ───────────────────────────────────────────────────────────────

func (b *Bot) handleMessage(ctx context.Context, m *tg.Message) {
	if m.Chat.Type != "private" {
		return
	}
	user := m.From.ID
	text := strings.TrimSpace(m.Text)
	// before admit: an inviter is stored only by the write that creates the user
	b.recordInvitation(ctx, user, text)
	if !b.admit(ctx, m.Chat.ID, user) {
		return
	}
	b.keepEmoji(ctx, m)

	if strings.HasPrefix(text, "/") {
		// A command typed with no arguments opens its screen (spec section 5);
		// with arguments it runs as it always did.
		if b.commandOff(ctx, m, text) {
			return
		}
		if b.openShortcut(ctx, m, text) {
			return
		}
		b.handleCommand(ctx, m, text)
		return
	}

	// What are we waiting for from this user?
	if st, ok := b.pendingFor(ctx, user); ok {
		switch st.kind {
		case pendingPassword:
			if text != "" {
				b.clearPending(ctx, user)
				b.tryPassword(ctx, m.Chat.ID, user, st, text)
				return
			}
		case pendingAttach:
			if kind, ref, has := tg.Extract(m); has {
				b.attach(ctx, m.Chat.ID, user, st, kind, ref, m.Caption, m)
				return
			}
			if lower := strings.ToLower(text); strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
				b.attachLink(ctx, m.Chat.ID, user, st, m, text)
				return
			}
		default:
			if h, ok := pendingHandlers[st.kind]; ok && h(ctx, b, m, st) {
				return
			}
		}
	}

	if b.runMessageHooks(ctx, m) {
		return
	}
	if b.lateProof(ctx, m, text) {
		return
	}
	if text == "" {
		return
	}
	b.redeem(ctx, m.Chat.ID, user, text, 0)
}

func (b *Bot) pendingFor(ctx context.Context, user int64) (pendingState, bool) {
	st, ok, err := b.state.Get(ctx, user)
	if err != nil {
		b.log.Warn("read state", "user", user, "err", err)
		b.noteError(err)
		return pendingState{}, false
	}
	return st, ok
}

func (b *Bot) setPending(ctx context.Context, user int64, st pendingState) {
	if err := b.state.Set(ctx, user, st, pendingTTL); err != nil {
		b.log.Warn("write state", "user", user, "err", err)
		b.noteError(err)
	}
}

func (b *Bot) clearPending(ctx context.Context, user int64) {
	if err := b.state.Del(ctx, user); err != nil {
		b.log.Warn("clear state", "user", user, "err", err)
	}
}

// admit records the user and decides whether the bot talks to them at all:
// a banned user is told once and ignored; while the bot is paused, only
// admins get through. Both answers come from the store, so every replica
// gives the same one.
func (b *Bot) admit(ctx context.Context, chatID, user int64) bool {
	u, err := b.store.TouchUser(ctx, user)
	if err != nil {
		// Best effort: a failed write costs one stale "last seen", not the
		// user's request. But a ban we could not read is a ban we cannot
		// enforce, so the error is worth an operator's eye.
		b.log.Warn("touch user", "user", user, "err", err)
		b.noteError(err)
		return true
	}
	if u.Banned() {
		b.sayKey(ctx, chatID, 0, "text.banned", nil)
		return false
	}
	if paused, _ := b.store.Setting(ctx, SettingPaused); paused == "1" {
		if _, err := b.store.Admin(ctx, user); err != nil {
			b.sayKey(ctx, chatID, 0, "text.paused", nil)
			return false
		}
	}
	return true
}

// SettingPaused is the settings key that switches the bot off for users.
// Admins keep working, so the person who paused it can unpause it.
const SettingPaused = "bot.paused"

func (b *Bot) limited(ctx context.Context, retryAfter time.Duration) {
	if b.status != nil {
		b.status.RateLimited(ctx, retryAfter)
	}
}

func (b *Bot) noteError(err error) {
	if b.status != nil {
		b.status.Error(err)
	}
}

// ── redeeming a code ───────────────────────────────────────────────────────

// redeem is the whole user-facing path: find the code, collect the evidence,
// ask the gate, act on the verdict. editMessage, when non-zero, is a message
// to edit in place (after a "I joined" button) instead of sending a new one.
func (b *Bot) redeem(ctx context.Context, chatID, user int64, raw string, editMessage int64) {
	// A guardian ticket is recognised on the raw text, before the slug is
	// lower-cased; one that does not verify is never treated as a code.
	if guardv1.HasPrefix(raw) {
		b.redeemTicket(ctx, chatID, user, raw, editMessage)
		return
	}
	if editMessage == 0 && b.sharedReport(ctx, chatID, user, raw) {
		return
	}
	slug, err := code.ParseSlug(raw)
	if err != nil {
		b.sayKey(ctx, chatID, editMessage, texts.KeyBadCode, nil)
		return
	}
	if b.guardianGate(ctx, chatID, editMessage, user, slug) {
		return
	}
	ctx, c, ok := b.openEntry(ctx, chatID, editMessage, user, slug)
	if !ok {
		return
	}

	ev, unverifiable := b.collect(ctx, c, user)
	v := gate.Decide(c, ev)
	if v.Reason != gate.ReasonJoinRequired {
		b.ack(ctx, "") // the files (or the refusal) are next: answer the press now
	}

	switch v.Reason {
	case gate.ReasonOK:
		if editMessage != 0 {
			// The wall they just passed (the «عضو شدم» press) has done its job.
			_ = b.tg.DeleteMessage(ctx, chatID, editMessage)
		}
		b.deliver(ctx, chatID, user, c, v)

	case gate.ReasonJoinRequired:
		if unverifiable && len(v.JoinChats) == len(unverifiableChats(v.JoinChats, ev)) {
			// Every missing chat is one we could not check. Telling the user
			// to join a chat they may already be in is wrong; telling them to
			// try again is honest.
			b.sayKey(ctx, chatID, editMessage, texts.KeyCannotVerify, nil)
			return
		}
		b.sayJoin(ctx, chatID, editMessage, user, v.JoinChats, v.Optional, entryOf(ctx, c)) // S40; optional locks are shown, never required

	case gate.ReasonPasswordRequired:
		b.setPending(ctx, user, pendingState{kind: pendingPassword, codeID: c.ID, slug: entryOf(ctx, c)})
		b.sayPassword(ctx, chatID, editMessage)

	case gate.ReasonPasswordLocked:
		b.sayLocked(ctx, chatID, editMessage, v.LockedUntil.Sub(b.now()))

	case gate.ReasonLimitReached:
		b.sayKey(ctx, chatID, editMessage, texts.KeyLimit, nil)

	case gate.ReasonExpired:
		b.saySupportable(ctx, chatID, editMessage, texts.KeyExpired)

	case gate.ReasonEntitlementRequired:
		if !b.paywall(ctx, chatID, editMessage, user, c) { // Lane P: offer the plans that unlock it
			b.sayKey(ctx, chatID, editMessage, texts.KeyEntitlement, nil)
		}

	case gate.ReasonSeriesRequired:
		if !b.seriesPaywall(ctx, chatID, editMessage, user, c) { // the episode of a paid series: offer it
			b.sayKey(ctx, chatID, editMessage, texts.KeyEntitlement, nil)
		}

	case gate.ReasonWrongToken:
		// An admin problem. The user gets a plain "unavailable"; the log gets
		// the reason, because the renter needs to re-upload.
		b.log.Warn("code has items from another token", "slug", slug)
		b.sayKey(ctx, chatID, editMessage, texts.KeyUnavailable, nil)

	default: // disabled, empty
		b.sayKey(ctx, chatID, editMessage, texts.KeyUnavailable, nil)
	}
}

// remember writes what a check found, so the panel can say how a lock
// performs (who was sent, who joined, who is still in). Best effort: a
// failed write must not cost the user their file.
func (b *Bot) remember(ctx context.Context, chat, user int64, member bool) {
	at := b.now()
	if err := b.store.RecordMembership(ctx, chat, user, member, at); err != nil {
		b.log.Warn("membership not recorded", "chat", chat, "err", err)
	}
	if b.report != nil && b.inst != "" {
		if err := b.report.Publish(ctx, sponsorv1.SubjMembership, sponsorv1.MembershipEvent{
			Instance: b.inst, ChatID: chat, UserID: user, Member: member, At: at,
		}); err != nil {
			b.log.Warn("membership not reported", "chat", chat, "err", err)
		}
	}
}

// collect gathers what the gate needs to know about this user and this code.
//
// The renter's own chats are checked through their paired ممبر bot when it
// covers the chat, and through the bot's token otherwise (members.go). The platform's sponsored chats are checked through
// the member-bot, which is admitted where this bot is not. A chat that could
// not be checked counts as not joined, and is remembered so the caller can
// tell "you must join" from "we could not tell".
func (b *Bot) collect(ctx context.Context, c code.Code, user int64) (gate.Evidence, bool) {
	ev := gate.Evidence{
		Now:              b.now(),
		Member:           map[int64]bool{},
		Sponsored:        b.sponsored.ChatIDs(),
		TokenFingerprint: b.fingerprint,
	}
	unverifiable := false
	var passed map[int64]bool // sponsored chats waved through because they could not be checked

	// A guardian ticket whose connection says "the guardian checks
	// membership": this bot's own locks are neither shown nor checked.
	skipOwn := false
	if g, ok := b.grantFor(ctx, user, c.Slug); ok && g == grantSkip {
		skipOwn = true
	}

	noJoin := skipOwn || !b.switchedOn(ctx, switches.Lock)
	for _, chat := range c.Gates.RequireMembership {
		if noJoin {
			ev.Member[chat] = true
			continue
		}
		in, known := b.isMember(ctx, chat, user)
		if !known {
			unverifiable = true
			continue
		}
		ev.Member[chat] = in
	}
	for _, chat := range ev.Sponsored {
		if _, already := ev.Member[chat]; already {
			continue
		}
		in, err := b.member.IsMember(ctx, chat, user)
		if err != nil {
			b.log.Info("sponsored membership check failed", "chat", chat, "err", err)
			// A platform lock must never stall a customer's bot: a slot the
			// platform signed as pass-if-unverifiable lets the user through
			// when nobody can say whether they joined. Nothing is reported,
			// so no join is paid for on a guess.
			if s, ok := b.sponsored.Lookup(chat); ok && s.PassIfUnverifiable {
				if passed == nil {
					passed = map[int64]bool{}
				}
				passed[chat] = true
				continue
			}
			unverifiable = true
			continue
		}
		ev.Member[chat] = in
		b.remember(ctx, chat, user, in)
	}

	if len(passed) > 0 {
		// Still shown as a button, but no longer required.
		kept := make([]int64, 0, len(ev.Sponsored))
		for _, chat := range ev.Sponsored {
			if passed[chat] {
				ev.Optional = append(ev.Optional, chat)
			} else {
				kept = append(kept, chat)
			}
		}
		ev.Sponsored = kept
	}

	if c.Gates.HasPassword() {
		if until, err := b.store.LockedUntil(ctx, c.ID, user); err == nil {
			ev.PasswordLockedUntil = until
		}
	}
	if c.Gates.MaxDownloadsPerUser > 0 {
		if n, err := b.store.Deliveries(ctx, c.ID, user); err == nil {
			ev.Deliveries = n
		}
	}
	for _, p := range evidenceProviders {
		if skipOwn && (p.Name == "locks" || p.Name == adsProvider) {
			continue // the lock library and the ads follow the bot's own locks
		}
		if p.Run(ctx, b, c, user, &ev) {
			unverifiable = true
		}
	}
	return ev, unverifiable
}

// unverifiableChats is the subset of missing chats that never got an answer.
func unverifiableChats(missing []int64, ev gate.Evidence) []int64 {
	var out []int64
	for _, c := range missing {
		if _, checked := ev.Member[c]; !checked {
			out = append(out, c)
		}
	}
	return out
}

// tryPassword is the second half of the password gate: the user answered.
func (b *Bot) tryPassword(ctx context.Context, chatID, user int64, st pendingState, attempt string) {
	ctx, ok := b.passwordEntry(ctx, chatID, user, st)
	if !ok {
		return
	}
	out, err := b.store.VerifyPassword(ctx, st.codeID, user, attempt, b.now())
	if err != nil {
		b.log.Error("verify password", "err", err)
		b.sayKey(ctx, chatID, 0, texts.KeyTryLater, nil)
		return
	}
	if !out.Verified {
		if !out.LockedUntil.IsZero() {
			b.sayLocked(ctx, chatID, 0, out.LockedUntil.Sub(b.now()))
			return
		}
		b.setPending(ctx, user, st) // they may try again
		b.sayWrongPassword(ctx, chatID)
		return
	}

	// Verified. Run the full gate again with that fact: the password was the
	// last unmet gate when we asked, but the download limit is still checked
	// last and membership may have changed since.
	c, err := b.store.Code(ctx, st.codeID)
	if err != nil {
		b.sayKey(ctx, chatID, 0, texts.KeyUnavailable, nil)
		return
	}
	ev, _ := b.collect(ctx, c, user)
	ev.PasswordVerified = true
	v := gate.Decide(c, ev)
	if v.Allowed {
		b.deliver(ctx, chatID, user, c, v)
		return
	}
	// Something else now stands in the way; go through the normal path,
	// which will say what.
	b.redeem(ctx, chatID, user, string(st.slug), 0)
}

// joinKeyboard builds the buttons for the chats still to join.
//
// Renter's chats get their link from settings (lock.<chat>); sponsored chats
// from the sponsor client. A shared-link slot's button is a callback that
// records the click intent before showing the campaign's one link
// (LAW-ADS-LINK-01); a legacy slot's URL is used exactly as given.
func (b *Bot) joinKeyboard(ctx context.Context, chats []int64, slug code.Slug) *tg.InlineKeyboardMarkup {
	kb := &tg.InlineKeyboardMarkup{}
	ads := b.adByChat(ctx)
	for _, chat := range chats {
		title, url := b.lockDisplay(ctx, chat)
		style := ""
		if a, ok := ads[chat]; ok && url == "" {
			title, url, style = adButton(a).Text, a.URL, a.Style // an ad's URL carries its attribution: used as given
		}
		shared := ""
		if s, ok := b.sponsored.Lookup(chat); ok {
			title, url, style = s.Title, s.JoinURL, ""
			if s.SharedLink {
				// One shared link for all bots (LAW-ADS-LINK-01): the button
				// records the click intent first, then shows the link.
				shared = sponsorJoinData(s.CampaignID, chat)
			}
		}
		if url == "" {
			// A required chat with no link is a renter configuration gap.
			// The user cannot act on a button that opens nothing.
			b.log.Warn("required chat has no join link", "chat", chat)
			continue
		}
		if shared != "" {
			kb.InlineKeyboard = append(kb.InlineKeyboard, []tg.InlineKeyboardButton{{Text: title, CallbackData: shared, Style: style}})
		} else {
			kb.InlineKeyboard = append(kb.InlineKeyboard, []tg.InlineKeyboardButton{{Text: title, URL: url, Style: style}})
		}
	}
	kb.InlineKeyboard = append(kb.InlineKeyboard, []tg.InlineKeyboardButton{
		{Text: b.label(ctx, "btn.joined"), CallbackData: "check:" + string(slug)},
	})
	return kb
}

// ── callbacks ──────────────────────────────────────────────────────────────

func (b *Bot) handleCallback(ctx context.Context, q *tg.CallbackQuery) {
	if q.Message == nil {
		return
	}
	if !b.admit(ctx, q.Message.Chat.ID, q.From.ID) {
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, "", false)
		return
	}
	if strings.HasPrefix(q.Data, bottext.CallbackPrefix) {
		if q = b.ownRouted(ctx, q); q == nil {
			return
		}
	}
	data := q.Data
	switch {
	case strings.HasPrefix(data, sponsorJoinPrefix):
		b.pressSponsorJoin(ctx, q)
	case strings.HasPrefix(data, "check:"):
		var once sync.Once
		ack := func(text string) {
			once.Do(func() { _ = b.tg.AnswerCallbackQuery(ctx, q.ID, text, false) })
		}
		b.redeem(withAck(ctx, ackFn(ack)), q.Message.Chat.ID, q.From.ID, strings.TrimPrefix(data, "check:"), q.Message.MessageID)
		ack("") // a press is always answered
	case b.pressOff(ctx, data):
		_ = b.tg.AnswerCallbackQuery(ctx, q.ID, lang.Own.FA("bot.feature_off"), true)
	case b.routeCallback(ctx, q):
		// a lane's route (RegisterCallback) answered the press
	default:
		// No route claims this button: it is from a screen that no longer
		// exists (spec S03). An admin is told and given a fresh home.
		b.answerStale(ctx, q)
	}
}

// ── inline ─────────────────────────────────────────────────────────────────

// handleInline answers a search. Only ungated codes are searchable — the
// store enforces that — so a non-member cannot learn what is behind a lock
// this way (UP-04).
func (b *Bot) handleInline(ctx context.Context, q *tg.InlineQuery) {
	text := strings.TrimSpace(q.Query)
	if len(text) < 2 || !b.flag(ctx, texts.KeyInlineOn) { // Lane D: inline search can be switched off
		_ = b.tg.AnswerInlineQuery(ctx, q.ID, nil)
		return
	}
	if b.libraryGatesEverything(ctx) { // Lane C: a mandatory library lock gates every code, so none is listed
		_ = b.tg.AnswerInlineQuery(ctx, q.ID, nil)
		return
	}
	codes, err := b.store.Search(ctx, text, 20)
	if err != nil {
		b.log.Warn("inline search", "err", err)
		_ = b.tg.AnswerInlineQuery(ctx, q.ID, nil)
		return
	}
	results := make([]tg.InlineResult, 0, len(codes))
	for _, c := range codes {
		r := tg.InlineResult{Type: "article", ID: string(c.ID), Title: c.Title, Description: string(c.Slug)}
		r.InputMessageContent.MessageText = string(c.Slug)
		results = append(results, r)
	}
	_ = b.tg.AnswerInlineQuery(ctx, q.ID, results)
}

// ── replying ───────────────────────────────────────────────────────────────

func (b *Bot) reply(ctx context.Context, chatID, editMessage int64, text string, kb *tg.InlineKeyboardMarkup) {
	b.replyID(ctx, chatID, editMessage, text, kb)
}

// replyID is reply that also says which message now shows text: editMessage
// when the edit worked, the new message's id otherwise, 0 when nothing could
// be sent. The UI kit needs it to keep editing the same menu message.
func (b *Bot) replyID(ctx context.Context, chatID, editMessage int64, text string, kb *tg.InlineKeyboardMarkup) int64 {
	var err error
	if editMessage != 0 {
		err = b.tg.EditMessageText(ctx, chatID, editMessage, text, kb)
		if err == nil {
			return editMessage
		}
		// "message is not modified" and friends: fall through to a new one.
	}
	var sentMsg tg.Message
	if sentMsg, err = b.tg.SendMessage(ctx, chatID, text, kb); err != nil && isParseError(err) {
		// Telegram refused the markup ("can't parse entities"). A user must
		// never get silence: log it loudly (it is a bug in the string) and
		// send the same words once as plain text.
		b.log.Error("send: HTML rejected, retrying as plain text", "cmd", cmdFromCtx(ctx), "chat", chatID, "err", err)
		if os, ok := b.optSender(); ok {
			_, err = os.SendMessageOpts(ctx, chatID, plainText(text), tg.SendOpts{ReplyMarkup: kb})
		}
	}
	if err != nil {
		var apiErr *tg.APIError
		if errors.As(err, &apiErr) {
			switch {
			case apiErr.IsBlocked():
				_ = b.store.MarkBlocked(ctx, chatID)
				return 0
			case apiErr.IsTooManyRequests():
				b.limited(ctx, apiErr.RetryAfter)
			}
		}
		b.log.Warn("send", "chat", chatID, "err", err)
		b.noteError(err)
		return 0
	}
	return sentMsg.MessageID
}

// humanWait is the exact delivery auto-delete delay in Persian.
func humanWait(d time.Duration) string { return ui.Seconds(int(d / time.Second)) }

// lockDisplay reads the renter's title and link for one of their chats.
func (b *Bot) lockDisplay(ctx context.Context, chat int64) (title, url string) {
	defer func() {
		if u := b.requestURL(ctx, chat); u != "" {
			url = u
		}
	}()
	raw, err := b.store.Setting(ctx, lockKey(chat))
	if err != nil || raw == "" {
		return fmt.Sprintf("عضویت در کانال %d", chat), ""
	}
	title, url, _ = strings.Cut(raw, "\n")
	if title == "" {
		title = "عضویت در کانال"
	}
	return title, url
}

func lockKey(chat int64) string { return fmt.Sprintf("lock.%d", chat) }

// ── texts ──────────────────────────────────────────────────────────────────

// The messages whose wording the renter may change are the texts package's
// defaults, so the bot and the editor can never disagree (spec section 7).
const (
	msgBadCode        = texts.DefaultBadCode
	msgNoSuchCode     = texts.DefaultNotFound
	msgTryLater       = texts.DefaultTryLater
	msgCannotVerify   = texts.DefaultCannotVerify
	msgJoinFirst      = texts.DefaultNotMember
	msgPasswordPrompt = texts.DefaultPassword
	msgWrongPassword  = texts.DefaultWrongPassword
	msgLocked         = texts.DefaultLocked
	msgLimit          = texts.DefaultLimit
	msgExpired        = texts.DefaultExpired
	msgEntitlement    = texts.DefaultEntitlement
	msgUnavailable    = texts.DefaultUnavailable
	msgSendFailed     = texts.DefaultSendFailed
)

type cmdCtxKey struct{}

// withCmd tags ctx with the command being handled, for error logs.
func withCmd(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, cmdCtxKey{}, name)
}

func cmdFromCtx(ctx context.Context) string {
	s, _ := ctx.Value(cmdCtxKey{}).(string)
	return s
}

// isParseError reports Telegram's 400 for text it cannot parse in HTML mode.
func isParseError(err error) bool {
	var apiErr *tg.APIError
	return errors.As(err, &apiErr) && apiErr.Code == 400 &&
		strings.Contains(strings.ToLower(apiErr.Description), "can't parse entities")
}

var tagRE = regexp.MustCompile(`</?(?:b|strong|i|em|u|ins|s|strike|del|a|code|pre|blockquote|tg-spoiler|span)(?:\s[^<>]*)?>`)

// plainText turns the bot's HTML into the words a person would read: the
// supported tags are dropped and the entities decoded.
func plainText(s string) string {
	return html.UnescapeString(tagRE.ReplaceAllString(s, ""))
}
