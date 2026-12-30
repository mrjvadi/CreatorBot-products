package bot

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/premium"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// PremiumChecker runs the premium test in a channel; *premium.Checker implements it.
type PremiumChecker interface {
	Check(ctx context.Context, chat int64) (premium.Result, error)
}

// Callback letters of the premium check: pick a channel, then run it there.
const (
	cbBPremPick = 'e'
	cbBPremRun  = 'g'
)

// errTooLong is a stay that does not fit a campaign's cycle.
var errTooLong = errors.New("bot: the stay is longer than a campaign's cycle")

// premiumCapable is what the last premium check found; a store that cannot say
// counts as not capable.
func (b *Bot) premiumCapable(ctx context.Context) bool {
	p, err := b.cfg.Banners.Store.PremiumState(ctx)
	if err != nil {
		b.noteErr(err)
		return false
	}
	return p.Checked && p.Capable
}

// The presets the buttons cycle through, in minutes.
func lifetimes() []int { return []int{0, 5, 10, 30, 60} }

// repeats: 0 means the replies come one after another.
func repeats() []int   { return []int{0, 1, 5, 10} }
func deletions() []int { return []int{0, 1, 5, 10, 30} }

// nextOf is the value after cur in a cycle of presets; a value not in the
// list starts the cycle again.
func nextOf(cycle []int, cur int) int {
	i := slices.Index(cycle, cur)
	return cycle[(i+1)%len(cycle)]
}

// applyToggle changes one of a banner's three choices to its next preset:
// "l" how long it stays, "m" how replies come, "r" when a repeat is deleted,
// "x" premium text.
func applyToggle(sp *banner.Spec, which string) {
	switch which {
	case "l":
		sp.LifetimeMinutes = nextOf(lifetimes(), sp.LifetimeMinutes)
		sp.StayFullCycle = sp.LifetimeMinutes == 0
	case "m":
		switch next := nextOf(repeats(), sp.RepeatEvery); {
		case sp.ReplyMode != banner.Repeat:
			sp.ReplyMode, sp.RepeatEvery = banner.Repeat, repeats()[1]
		case next == 0:
			sp.ReplyMode, sp.RepeatEvery, sp.RepeatDelete = banner.Sequential, 0, 0
		default:
			sp.RepeatEvery = next
		}
		if sp.ReplyMode == banner.Repeat {
			sp.RepeatEvery = max(sp.RepeatEvery, int(banner.MinRepeatEvery(len(sp.Replies))/time.Minute))
		}
	case "r":
		sp.RepeatDelete = nextOf(deletions(), sp.RepeatDelete)
	case "x":
		sp.Premium = !sp.Premium
	}
}

// modeOf is the banner's choices as the page shows them.
func (b *Bot) modeOf(ctx context.Context, x store.Banner) texts.Mode {
	m := texts.Mode{LifetimeMinutes: int(x.Lifetime / time.Minute), Repeat: x.ReplyMode == banner.Repeat, Every: int(x.RepeatEvery / time.Minute),
		Delete: int(x.RepeatDelete / time.Minute), Premium: x.Premium, HasEmoji: x.Content.HasCustomEmoji() || slices.ContainsFunc(x.Replies,
			func(r banner.Reply) bool { return r.Content.HasCustomEmoji() })}
	p, err := b.cfg.Banners.Store.PremiumState(ctx)
	switch {
	case err != nil:
		b.noteErr(err)
	case p.Checked && p.Capable:
		m.PremiumState = texts.PremiumYes
	case p.Checked:
		m.PremiumState = texts.PremiumNo
	}
	return m
}

// modeRows are the buttons of the three choices on a banner's page.
func modeRows(p texts.Printer, sid string, m texts.Mode) [][]tg.InlineKeyboardButton {
	rows := [][]tg.InlineKeyboardButton{
		row(btn(texts.LifetimeLabel(p, m.LifetimeMinutes), bcb(cbBToggle, sid+":l"))),
		row(btn(texts.RepliesLabel(p, m), bcb(cbBToggle, sid+":m"))),
	}
	if m.Repeat {
		rows = append(rows, row(btn(texts.DeleteRepliesLabel(p, m.Delete), bcb(cbBToggle, sid+":r"))))
	}
	return append(rows, row(btn(texts.Switch(p, texts.BtnPremium, m.Premium), bcb(cbBToggle, sid+":x")), btn(p.T(texts.BtnPremiumCheck), bcb(cbBPremPick, ""))))
}

// lifetimeFits reports whether a banner may stay that long in every running
// or waiting campaign that uses it.
func (b *Bot) lifetimeFits(ctx context.Context, id int32, minutes int) (bool, error) {
	cs, err := b.cfg.Banners.Store.Campaigns(ctx)
	if err != nil {
		return false, fmt.Errorf("listing campaigns: %w", err)
	}
	probe := banner.Banner{Lifetime: time.Duration(minutes) * time.Minute}
	for _, c := range cs {
		if c.State != banner.Ended && slices.Contains(c.BannerIDs, id) && !banner.LifetimeFits(c.Campaign, probe) {
			return false, nil
		}
	}
	return true, nil
}

// premiumPick lists the channels the check may run in.
func (b *Bot) premiumPick(ctx context.Context) screen {
	chs, err := b.cfg.Banners.Store.Channels(ctx)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	p := b.words(ctx)
	var rows [][]tg.InlineKeyboardButton
	for _, c := range chs {
		if c.OK() && len(c.Missing()) == 0 && len(rows) < 8 {
			rows = append(rows, row(btn(p.T(texts.BtnChannel, kitlang.V{"title": clipTitle(c.Title)}), bcb(cbBPremRun, strconv.FormatInt(c.ChatID, 10)))))
		}
	}
	if len(rows) == 0 {
		return b.say(ctx, texts.PremiumNoChannel, bcb(cbBMenu, ""))
	}
	return screen{p.T(texts.PremiumPickAsk), keyboard(append(rows, navRow(p, bcb(cbBMenu, "")))...)}
}

// premiumRun runs the test in the chosen channel and says what it found.
func (b *Bot) premiumRun(ctx context.Context, arg string) *screen {
	chat, err := strconv.ParseInt(arg, 10, 64)
	if err != nil || b.cfg.Banners.Premium == nil {
		return nil
	}
	res, err := b.cfg.Banners.Premium.Check(ctx, chat)
	switch {
	case errors.Is(err, premium.ErrChannel):
		s := b.say(ctx, texts.PremiumBadChan, bcb(cbBMenu, ""))
		return &s
	case err != nil:
		b.log.Warn("premium check failed", "err", err)
		s := b.say(ctx, texts.PremiumFailed, bcb(cbBMenu, ""))
		return &s
	}
	p := b.words(ctx)
	s := screen{texts.PremiumResult(p, res.Capable), keyboard(navRow(p, bcb(cbBMenu, "")))}
	return &s
}
