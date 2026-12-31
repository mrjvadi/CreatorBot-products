package bot

import (
	"context"
	"github.com/mrjvadi/products/kit/plantype"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/bottext"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/vpn/internal/switches"
)

// Forced join. What is never behind it: services already bought and their
// links, renewals, payments and receipts, the wallet, support, and admins.

// ForceJoin is what the lock needs from outside; nil: the bot has no lock.
type ForceJoin struct {
	Locks   func(ctx context.Context) ([]forcejoin.Lock, error)
	Members forcejoin.Members
	Chats   forcejoin.ChatGetter
	On      func(ctx context.Context, key string) bool
}

// reach is how much of the lock's scope an action belongs to.
type reach int

const (
	free     reach = iota // never locked
	buying                // locked in both scopes
	anything              // locked when the whole bot is
)

func callbackReach(verb string) reach {
	switch verb {
	case "b", "cu", "tr":
		return buying
	case "m", "y", "w", "s", "rp", "pa", "n", "fj", "lg":
		return free
	}
	return anything
}

func commandReach(cmd string) reach {
	switch cmd {
	case "buy":
		return buying
	case "support", "services", "wallet", "lang":
		return free
	}
	return anything
}

func textReach(flow string) reach {
	switch flow {
	case flowCustomGB, flowCustomDays:
		return buying
	case flowTopup, flowCode, flowHash:
		return free
	}
	return anything
}

func (b *Bot) newWall(cfg *ForceJoin) (*forcejoin.Engine, error) {
	if cfg == nil {
		return nil, nil
	}
	return forcejoin.New(forcejoin.Config{PlanProvider: plantype.Shared().Plan, Members: cfg.Members, Chats: cfg.Chats, Now: b.now, Log: b.log,
		CacheFor: time.Minute, Unverifiable: b.lockBroken})
}

// wallFor checks what an action of level asks of the user now. It is the one
// decision of the lock, for the bot and the web app. A lock that cannot be read
// or checked never opens.
func (b *Bot) wallFor(ctx context.Context, user int64, level reach) (forcejoin.Result, bool, error) {
	lock := b.cfg.ForceJoin
	if b.wall == nil || level == free || !lock.On(ctx, switches.ForceJoin) {
		return forcejoin.Result{}, false, nil
	}
	if level == anything && !lock.On(ctx, switches.ForceJoinAll) {
		return forcejoin.Result{}, false, nil
	}
	if _, err := b.st.Admin(ctx, user); err == nil {
		return forcejoin.Result{}, false, nil
	}
	locks, err := lock.Locks(ctx)
	if err != nil {
		return forcejoin.Result{}, true, err
	}
	res := b.wall.Check(ctx, user, forcejoin.Items(locks), forcejoin.CheckOptions{Warn: true})
	return res, !res.Open(), nil
}

// blockedByWall shows the wall instead of doing an action the user has to join
// first, and keeps the action for «عضو شدم».
func (b *Bot) blockedByWall(r req, level reach, action, text string) bool {
	res, locked, err := b.wallFor(r.ctx, r.user, level)
	switch {
	case err != nil:
		b.oops(r, err)
		return true
	case !locked:
		return false
	}
	if err := b.pending.Save(r.ctx, r.user, action); err != nil {
		b.log.Warn("pending action not kept", "user", r.user, "err", err)
	}
	b.show(r, b.wallKeyboard(r.ctx, res, text), say(text))
	return true
}

// channelButtons is a button per channel still to join, then «عضو شدم».
func (b *Bot) channelButtons(ctx context.Context, res forcejoin.Result) *tg.InlineKeyboardMarkup {
	channel, _ := b.words.Label(ctx, "join.channel")
	done, _ := b.words.Label(ctx, "join.done")
	return b.wall.Keyboard(ctx, res, forcejoin.Words{Prefix: "📢 ", Default: channel, Joined: done, Data: "fj",
		Style: botkit.StyleSuccess, SkipUnlinked: false})
}

// wallKeyboard is the channels still to join and «عضو شدم», then what a
// customer can reach without joining.
func (b *Bot) wallKeyboard(ctx context.Context, res forcejoin.Result, text string) *bottext.Keyboard {
	kb := b.channelButtons(ctx, res)
	screen := "join_wall"
	if text == "join.still" {
		screen = "join_still"
	}
	out := bottext.NewKeyboard(screen)
	for _, line := range kb.InlineKeyboard {
		slots := make([]bottext.Slot, len(line))
		for i, button := range line {
			slots[i] = bottext.Slot{Button: button}
			slots[i].Key = "join.channel"
			if button.CallbackData == "fj" {
				slots[i].Key = "join.done"
			}
		}
		out.Row(slots...)
	}
	// what is never locked is one press away
	out.Row(b.btn(ctx, "menu.services", "m:l:0"), b.btn(ctx, "menu.support", "s"))
	return out
}

// onJoined is «عضو شدم»: check again and carry on with what was asked.
func (b *Bot) onJoined(r req) {
	action := b.pending.Take(r.ctx, r.user)
	verb, _, _ := strings.Cut(action, ":")
	level := callbackReach(verb)
	if cmd, ok := strings.CutPrefix(action, "/"); ok {
		level = commandReach(cmd)
	}
	if level == free {
		level = anything
	}
	if b.blockedByWall(r, level, action, "join.still") {
		return
	}
	switch {
	case verb == "/buy":
		b.buyLocations(r)
	case level == buying || verb == "f" || verb == "rf":
		b.dispatch(r, action)
	default:
		b.home(r)
	}
}

// lockBroken tells the admins that a lock cannot be checked.
func (b *Bot) lockBroken(ctx context.Context, it forcejoin.Item) {
	admins, err := b.st.Admins(ctx)
	if err != nil {
		b.log.Warn("admins not read", "err", err)
		return
	}
	for _, a := range admins {
		r := req{ctx: b.speaking(ctx, a.TelegramID), user: a.TelegramID, chat: a.TelegramID}
		b.show(r, nil, say("join.broken", "title", it.Title))
	}
}
