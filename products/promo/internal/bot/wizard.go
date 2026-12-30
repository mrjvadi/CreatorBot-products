package bot

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/texts"
)

const maxPickerChannels = 8

// routeWizard handles the buttons of the four-step wizard. Every step is
// judged on the draft held for this admin; a button from an old message
// finds no draft and says so.
func (b *Bot) routeWizard(ctx context.Context, a admin.Admin, data string) (string, *screen) {
	if !a.Can(admin.Ads) {
		return b.words(ctx).T(texts.NoPermission), nil
	}
	if data == cbNew {
		b.drafts.start(ctx, a.TelegramID)
		s := b.channelStep(ctx)
		return "", &s
	}
	d, ok := b.drafts.get(ctx, a.TelegramID)
	if !ok {
		return texts.WizardExpired(b.words(ctx)), nil
	}
	prefix := data
	if i := strings.Index(data, ":"); i >= 0 {
		prefix = data[:i+1]
	}
	arg := strings.TrimPrefix(data, prefix)
	var s screen
	switch prefix {
	case wzChan:
		s = b.pickChannel(ctx, a.TelegramID, arg)
	case wzMode:
		s = b.pickMode(ctx, a.TelegramID, arg == "1")
	case wzAll:
		s = b.pickAll(ctx, a.TelegramID)
	case wzTags:
		s = b.tagStep(ctx, a.TelegramID)
	case wzTag:
		s = b.toggleTag(ctx, a.TelegramID, arg)
	case wzTagsOK:
		s = b.tagsDone(ctx, a.TelegramID, d)
	case wzWhen:
		s = b.pickWhen(ctx, a.TelegramID, arg)
	case wzCreate:
		return b.create(ctx, a, d)
	default:
		return "", nil
	}
	return "", &s
}

// channelStep lists the channels the paired ممبرها administer.
func (b *Bot) channelStep(ctx context.Context) screen {
	l, err := b.peers.Channels(ctx)
	if err != nil {
		b.noteErr(err)
	}
	p := b.words(ctx)
	var rows [][]tg.InlineKeyboardButton
	for _, c := range l.Channels {
		if !c.OK || c.URL == "" || len(rows) >= maxPickerChannels {
			continue
		}
		rows = append(rows, row(btn(p.T(texts.BtnChannel, kitlang.V{"title": clipTitle(c.Title)}), wzChan+strconv.FormatInt(c.ChatID, 10))))
	}
	return screen{texts.WizChannel(p, len(rows) > 0), keyboard(append(rows, cancelRow(p))...)}
}

func clipTitle(s string) string {
	r := []rune(s)
	if len(r) <= 40 {
		return s
	}
	return string(r[:39]) + "…"
}

func (b *Bot) pickChannel(ctx context.Context, user int64, arg string) screen {
	chat, err := strconv.ParseInt(arg, 10, 64)
	if err != nil || chat >= 0 {
		return b.channelStep(ctx)
	}
	l, _ := b.peers.Channels(ctx)
	for _, c := range l.Channels {
		if c.ChatID == chat && c.OK && c.URL != "" {
			b.drafts.update(ctx, user, func(d *draft) { d.chatID, d.title, d.url, d.step = chat, c.Title, c.URL, stepMode })
			return modeStep(b.words(ctx))
		}
	}
	return b.channelStep(ctx)
}

// typedLink takes a channel link typed in the chat while the wizard waits for
// one. handled is false when the message is not for the wizard.
func (b *Bot) typedLink(ctx context.Context, a admin.Admin, m *tg.Message) (screen, bool) {
	d, ok := b.drafts.get(ctx, a.TelegramID)
	if !ok || d.step != stepChannel || !a.Can(admin.Ads) {
		return screen{}, false
	}
	url := strings.TrimSpace(m.Text)
	name := strings.TrimPrefix(url, "https://t.me/")
	if !strings.HasPrefix(url, "https://t.me/") || name == "" || strings.ContainsAny(name, " /\n") {
		p := b.words(ctx)
		return screen{p.T(texts.BadLink), keyboard(cancelRow(p))}, true
	}
	b.drafts.update(ctx, a.TelegramID, func(d *draft) { d.chatID, d.title, d.url, d.step = 0, "@"+name, url, stepMode })
	return modeStep(b.words(ctx)), true
}

// cancelRow leaves the wizard.
func cancelRow(p texts.Printer) []tg.InlineKeyboardButton {
	return row(btn(p.T(texts.BtnCancel), cbHome))
}

func modeStep(p texts.Printer) screen {
	return screen{p.T(texts.WizMode), keyboard(
		row(styled(btn(p.T(texts.BtnMust), wzMode+"1"), "primary"), btn(p.T(texts.BtnOptional), wzMode+"0")),
		cancelRow(p))}
}

func (b *Bot) pickMode(ctx context.Context, user int64, mandatory bool) screen {
	d := b.drafts.update(ctx, user, func(d *draft) { d.mandatory, d.linkNote, d.step = mandatory, false, stepWhere })
	if mandatory && d.chatID == 0 {
		// A typed link has no chat to check, so it can only be a suggestion.
		b.drafts.update(ctx, user, func(d *draft) { d.mandatory, d.linkNote = false, true })
	}
	return whereStep(b.words(ctx))
}

func whereStep(p texts.Printer) screen {
	return screen{p.T(texts.WizWhere), keyboard(
		row(btn(p.T(texts.BtnAllBots), wzAll), btn(p.T(texts.BtnTags), wzTags)),
		cancelRow(p))}
}

func (b *Bot) pickAll(ctx context.Context, user int64) screen {
	b.drafts.update(ctx, user, func(d *draft) { d.target, d.tags, d.tagNames, d.step = ads.TargetAll, nil, nil, stepWhen })
	return whenStep(b.words(ctx))
}

func whenStep(p texts.Printer) screen {
	var rows [][]tg.InlineKeyboardButton
	for _, k := range []string{texts.WhenAlways, texts.WhenDay, texts.WhenNight, texts.WhenFriday} {
		rows = append(rows, row(btn(texts.WhenLabel(p, k), wzWhen+k)))
	}
	return screen{p.T(texts.WizWhen), keyboard(append(rows, cancelRow(p))...)}
}

func (b *Bot) tagStep(ctx context.Context, user int64) screen {
	b.drafts.update(ctx, user, func(d *draft) { d.step = stepTags })
	return b.tagScreen(ctx, user)
}

func (b *Bot) tagScreen(ctx context.Context, user int64) screen {
	d, _ := b.drafts.get(ctx, user)
	tags, err := b.st.Tags(ctx)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, "")
	}
	p := b.words(ctx)
	if len(tags) == 0 {
		return screen{texts.NoTags(p), keyboard(row(btn(p.T(texts.BtnAllBots), wzAll)), cancelRow(p))}
	}
	var rows [][]tg.InlineKeyboardButton
	for _, t := range tags {
		label := texts.BtnTagOff
		if slices.Contains(d.tags, t.ID) {
			label = texts.BtnTagOn
		}
		rows = append(rows, row(btn(p.T(label, kitlang.V{"name": clipTitle(t.Name)}), wzTag+itoa(t.ID))))
	}
	rows = append(rows, row(styled(btn(p.T(texts.BtnDone), wzTagsOK), "primary")), cancelRow(p))
	return screen{texts.WizTags(p, d.tagNames), keyboard(rows...)}
}

func (b *Bot) toggleTag(ctx context.Context, user int64, arg string) screen {
	n, err := strconv.ParseInt(arg, 10, 64)
	tags, terr := b.st.Tags(ctx)
	if err != nil || terr != nil || n < 1 || n > math.MaxInt32 {
		return b.tagScreen(ctx, user)
	}
	b.drafts.update(ctx, user, func(d *draft) {
		d.tags, d.tagNames = toggled(d.tags, int32(n)), nil //nolint:gosec // n is checked to be within 1..MaxInt32 above
		for _, t := range tags {
			for _, id := range d.tags {
				if id == t.ID {
					d.tagNames = append(d.tagNames, t.Name)
				}
			}
		}
	})
	return b.tagScreen(ctx, user)
}

func toggled(ids []int32, id int32) []int32 {
	out := make([]int32, 0, len(ids)+1)
	found := false
	for _, x := range ids {
		if x == id {
			found = true
			continue
		}
		out = append(out, x)
	}
	if !found {
		out = append(out, id)
	}
	return out
}

func (b *Bot) tagsDone(ctx context.Context, user int64, d draft) screen {
	if len(d.tags) == 0 {
		return b.tagScreen(ctx, user)
	}
	b.drafts.update(ctx, user, func(d *draft) { d.target, d.step = ads.TargetTags, stepWhen })
	return whenStep(b.words(ctx))
}

func (b *Bot) pickWhen(ctx context.Context, user int64, key string) screen {
	d := b.drafts.update(ctx, user, func(d *draft) { d.when, d.step = key, stepConfirm })
	p := b.words(ctx)
	where := texts.WhereAll(p)
	if d.target == ads.TargetTags {
		where = texts.WhereTags(p, d.tagNames)
	}
	sum := texts.Summary{Title: d.title, Where: where, When: texts.WhenLabel(p, key), Mandatory: d.mandatory, LinkNote: d.linkNote}
	return screen{sum.Text(p), keyboard(row(styled(btn(p.T(texts.BtnStart), wzCreate), "success")), cancelRow(p))}
}

// create saves the ad and starts it. The draft is dropped first, so a second
// tap on the same button cannot make a second ad. A save that did not finish
// shows the list, where what was made can be seen.
func (b *Bot) create(ctx context.Context, a admin.Admin, d draft) (string, *screen) {
	p := b.words(ctx)
	if d.step != stepConfirm {
		return texts.WizardExpired(p), nil
	}
	b.drafts.drop(ctx, a.TelegramID)
	spec, err := b.specWithLabel(ctx, specOf(d)).Normalize()
	if err != nil {
		b.log.Warn("wizard produced an invalid ad", "err", err)
		return p.T(texts.Busy), nil
	}
	made, err := b.st.CreateAd(ctx, spec, a.TelegramID)
	if err == nil {
		made, err = b.st.ChangeState(ctx, made.ID, made.Version, ads.Resume, b.now().UnixMilli())
	}
	if err != nil {
		b.log.Warn("creating an ad", "err", err)
		s := b.listScreen(ctx, 0)
		return texts.CreateFailed(p), &s
	}
	s := b.adScreen(ctx, made.ID)
	return p.T(texts.Created), &s
}

// specWithLabel writes the button's words in the bot's own language: the people
// of the connected bots read them, not the admin who made it.
func (b *Bot) specWithLabel(ctx context.Context, s ads.Spec) ads.Spec {
	p := b.cfg.Lang.Bundle.Printer(b.cfg.Lang.Code(ctx))
	s.Label = ads.ClipLabel(p.T("link.default_label", kitlang.V{"title": s.Title}))
	return s
}

func specOf(d draft) ads.Spec {
	s := ads.Spec{ChatID: d.chatID, Title: d.title, URL: d.url, Mandatory: d.mandatory,
		Target: ads.Target{Kind: d.target, Tags: d.tags}, Windows: windowsOf(d.when)}
	if s.Target.Kind == "" {
		s.Target.Kind = ads.TargetAll
	}
	return s
}

// windowsOf is the daily windows a preset stands for (Tehran time).
func windowsOf(key string) []linkv1.Window {
	const every = 0x7f
	switch key {
	case texts.WhenDay:
		return []linkv1.Window{{Days: every, From: 8 * 60, To: 22 * 60}}
	case texts.WhenNight:
		return []linkv1.Window{{Days: every, From: 20 * 60, To: 2 * 60}}
	case texts.WhenFriday:
		return []linkv1.Window{{Days: 1 << 5, From: 0, To: 0}}
	}
	return nil
}
