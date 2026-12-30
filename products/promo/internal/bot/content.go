package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/tg"

	kitlang "github.com/mrjvadi/products/kit/lang"
	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// contentFlow names the add-content state in the botkit state store (the same
// slot as the wizard: one unfinished thing per admin).
const contentFlow = "promo.content"

// Modes of the add-content flow.
const (
	modeNew     = "new"     // waiting for the main post of a banner with replies
	modeSimple  = "simple"  // waiting for a single post
	modeReplies = "replies" // banner chosen; waiting for a reply or its minutes
)

type content struct {
	Mode    string `json:"m"`
	Banner  int32  `json:"b,omitempty"`
	Pending int64  `json:"p,omitempty"` // a reply message waiting for its minutes
	// PendingContent is what that reply said, kept for premium text.
	PendingContent banner.Content `json:"pc,omitzero"`
}

func (b *Bot) contentGet(ctx context.Context, user int64) (content, bool) {
	flow, err := b.drafts.states.Get(ctx, user)
	if err != nil {
		if !errors.Is(err, botkit.ErrExpired) {
			b.log.Warn("reading the content flow", "err", err)
		}
		return content{}, false
	}
	var c content
	if flow.Name != contentFlow || flow.Decode(&c) != nil {
		return content{}, false
	}
	return c, true
}

func (b *Bot) contentPut(ctx context.Context, user int64, c content) {
	if err := b.drafts.states.Set(ctx, user, contentFlow, c); err != nil {
		b.log.Warn("saving the content flow", "err", err)
	}
}

func (b *Bot) contentDrop(ctx context.Context, user int64) {
	if b.cfg.Banners == nil {
		return
	}
	if _, ok := b.contentGet(ctx, user); ok {
		b.drafts.drop(ctx, user)
	}
}

// routeContent handles the buttons of the add-content flow.
func (b *Bot) routeContent(ctx context.Context, a admin.Admin, code rune, arg string) (string, *screen) {
	user := a.TelegramID
	show := func(s screen) (string, *screen) { return "", &s }
	switch code {
	case cbBNew:
		b.drafts.drop(ctx, user)
		p := b.words(ctx)
		return show(screen{p.T(texts.ContentMenu), keyboard(
			row(btn(p.T(texts.BtnNewBanner), bcb(cbBMode, "n"))), row(btn(p.T(texts.BtnReplyTo), bcb(cbBMode, "r"))),
			row(btn(p.T(texts.BtnSimplePost), bcb(cbBMode, "s"))), navRow(p, bcb(cbBMenu, "")))})
	case cbBMode:
		return b.chooseMode(ctx, user, arg)
	case cbBPick:
		n, err := strconv.Atoi(arg)
		if err != nil {
			return "", nil
		}
		b.contentPut(ctx, user, content{Mode: modeReplies, Banner: int32(n)}) //nolint:gosec // an id out of range finds no banner
		return show(b.contentStep(ctx, texts.AskReply))
	case cbBDuration:
		c, ok := b.contentGet(ctx, user)
		n, err := strconv.Atoi(arg)
		if !ok || c.Pending == 0 || err != nil {
			return texts.ContentStale(b.words(ctx)), nil
		}
		s := b.addReply(ctx, user, c, n)
		return "", &s
	case cbBDone:
		c, ok := b.contentGet(ctx, user)
		b.drafts.drop(ctx, user)
		if !ok {
			return show(b.bannersHome(ctx))
		}
		return show(b.bannerView(ctx, c.Banner))
	}
	return "", nil
}

// contentStep asks for something, with the way out under it.
func (b *Bot) contentStep(ctx context.Context, key string) screen {
	p := b.words(ctx)
	return contentScreen(p, p.T(key))
}

func contentScreen(p texts.Printer, text string) screen {
	return screen{text, keyboard(row(btn(p.T(texts.BtnCancel), bcb(cbBMenu, ""))))}
}

func (b *Bot) chooseMode(ctx context.Context, user int64, arg string) (string, *screen) {
	switch arg {
	case "n":
		b.contentPut(ctx, user, content{Mode: modeNew})
		s := b.contentStep(ctx, texts.AskMain)
		return "", &s
	case "s":
		b.contentPut(ctx, user, content{Mode: modeSimple})
		s := b.contentStep(ctx, texts.AskSimple)
		return "", &s
	case "r":
		s := b.pickBanner(ctx)
		return "", &s
	}
	return "", nil
}

func (b *Bot) pickBanner(ctx context.Context) screen {
	all, err := b.cfg.Banners.Store.Banners(ctx)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	p := b.words(ctx)
	if len(all) == 0 {
		return screen{texts.NoBanners(p), keyboard(navRow(p, bcb(cbBMenu, "")))}
	}
	var rows [][]tg.InlineKeyboardButton
	for _, x := range all[:min(len(all), 8)] {
		rows = append(rows, row(btn(rowOf(x).Label(p), bcb(cbBPick, strconv.Itoa(int(x.ID))))))
	}
	return screen{p.T(texts.PickBanner), keyboard(append(rows, navRow(p, bcb(cbBNew, "")))...)}
}

// isContent reports whether a message is something the bot can copy.
func isContent(m *tg.Message) bool {
	return m.Text != "" || m.Caption != "" || len(m.Photo) > 0 || m.Document != nil || m.Video != nil || m.Audio != nil ||
		m.Voice != nil || m.Animation != nil || m.VideoNote != nil || m.Sticker != nil
}

// contentMessage takes what an admin sends while the add-content flow waits for
// it. handled is false when the message is not for the flow.
func (b *Bot) contentMessage(ctx context.Context, a admin.Admin, m *tg.Message) (screen, bool) {
	if b.cfg.Banners == nil || !a.Can(admin.Banners) || !b.on(ctx, texts.FeatureBanners) {
		return screen{}, false
	}
	c, ok := b.contentGet(ctx, a.TelegramID)
	if !ok {
		return screen{}, false
	}
	switch {
	case c.Mode == modeReplies && c.Pending != 0:
		n, err := strconv.Atoi(strings.TrimSpace(m.Text))
		if err != nil || n < 1 || n > banner.MaxMinutes {
			p := b.words(ctx)
			return screen{texts.BadMinutes(p, banner.MaxMinutes), durationKeyboard(p)}, true
		}
		return b.addReply(ctx, a.TelegramID, c, n), true
	case !isContent(m):
		return b.contentStep(ctx, texts.NotContent), true
	case m.MediaGroupID != "":
		return b.contentStep(ctx, texts.AlbumNotYet), true
	case c.Mode == modeReplies:
		c.Pending, c.PendingContent = m.MessageID, contentOf(m)
		b.contentPut(ctx, a.TelegramID, c)
		p := b.words(ctx)
		return screen{p.T(texts.AskDuration), durationKeyboard(p)}, true
	}
	return b.createBanner(ctx, a, c, m), true
}

// durationKeyboard is the four usual stays, two to a row.
func durationKeyboard(p texts.Printer) *tg.InlineKeyboardMarkup {
	minutes := func(n int) tg.InlineKeyboardButton {
		return btn(p.T(texts.BtnMinutes, kitlang.V{"count": n}), bcb(cbBDuration, strconv.Itoa(n)))
	}
	return keyboard(row(minutes(5), minutes(10)), row(minutes(30), minutes(60)), row(btn(p.T(texts.BtnCancel), bcb(cbBMenu, ""))))
}

// createBanner makes the banner from the main message.
func (b *Bot) createBanner(ctx context.Context, a admin.Admin, c content, m *tg.Message) screen {
	st := b.cfg.Banners.Store
	name := autoName(m)
	if name == "" {
		all, _ := st.Banners(ctx)
		name = texts.BannerName(b.words(ctx), len(all)+1)
	}
	x, err := st.CreateBanner(ctx, m.Chat.ID, m.MessageID, banner.Spec{Name: name, Content: contentOf(m)}, a.TelegramID)
	if err != nil {
		b.log.Warn("creating a banner", "err", err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	if c.Mode == modeSimple {
		b.drafts.drop(ctx, a.TelegramID)
		return b.bannerView(ctx, x.ID)
	}
	b.contentPut(ctx, a.TelegramID, content{Mode: modeReplies, Banner: x.ID})
	p := b.words(ctx)
	return screen{texts.BannerAdded(p, x.Name), doneKeyboard(p)}
}

// addReply stores the pending reply with its minutes.
func (b *Bot) addReply(ctx context.Context, user int64, c content, minutes int) screen {
	x, err := b.cfg.Banners.Store.AddReply(ctx, c.Banner, c.Pending, minutes, c.PendingContent)
	if err != nil {
		var f *banner.FieldError
		if errors.Is(err, store.ErrInvalid) {
			p := b.words(ctx)
			return contentScreen(p, texts.TooManyReplies(p, banner.MaxReplies))
		}
		if errors.As(err, &f) {
			p := b.words(ctx)
			return screen{texts.BadMinutes(p, banner.MaxMinutes), durationKeyboard(p)}
		}
		b.log.Warn("adding a reply", "err", err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	b.contentPut(ctx, user, content{Mode: modeReplies, Banner: c.Banner})
	p := b.words(ctx)
	return screen{texts.ReplyAdded(p, len(x.Replies), minutes), doneKeyboard(p)}
}

// doneKeyboard ends the adding of replies.
func doneKeyboard(p texts.Printer) *tg.InlineKeyboardMarkup {
	return keyboard(row(styled(btn(p.T(texts.BtnDoneAdding), bcb(cbBDone, "")), "primary")))
}

// autoName is the first line of what the admin sent, as the banner's name.
func autoName(m *tg.Message) string {
	t := m.Text
	if t == "" {
		t = m.Caption
	}
	first, _, _ := strings.Cut(strings.TrimSpace(t), "\n")
	r := []rune(first)
	if len(r) > 32 {
		r = r[:32]
	}
	return strings.TrimSpace(string(r))
}

// contentOf is the text of a post as the admin sent it, with its formatting, so
// a post with premium emoji can be rebuilt without them.
func contentOf(m *tg.Message) banner.Content {
	text, es, caption := m.Text, m.Entities, false
	if text == "" {
		text, es, caption = m.Caption, m.CaptionEntities, true
	}
	c := banner.Content{Text: text, Caption: caption && text != "", Media: mediaOf(m)}
	for _, e := range es {
		c.Entities = append(c.Entities, banner.Entity{Type: e.Type, Offset: e.Offset, Length: e.Length, URL: e.URL, Language: e.Language, CustomEmojiID: e.CustomEmojiID})
	}
	return c
}

// mediaOf is the file of a post a helper bot could send again; nil for text and
// for the kinds a helper does not take. An animation also carries a document,
// so it is looked for first.
func mediaOf(m *tg.Message) *banner.Media {
	switch {
	case m.Animation != nil:
		return &banner.Media{Kind: "animation", FileID: m.Animation.FileID}
	case len(m.Photo) > 0:
		return &banner.Media{Kind: "photo", FileID: m.Photo[len(m.Photo)-1].FileID}
	case m.Video != nil:
		return &banner.Media{Kind: "video", FileID: m.Video.FileID}
	case m.Document != nil:
		return &banner.Media{Kind: "document", FileID: m.Document.FileID}
	}
	return nil
}
