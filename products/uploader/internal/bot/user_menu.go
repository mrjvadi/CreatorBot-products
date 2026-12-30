package bot

import (
	"context"
	"html"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/switches"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Lane D: the user menu (a reply keyboard), the browse lists, text search and
// the buttons under the welcome. Everything is off until the renter turns it
// on, and lists show only codes with no gate of their own (UP-04) — and none at
// all while a mandatory library lock gates every code, exactly like inline
// search.

var pendingMenuSearch = RegisterPending("menu_search", menuSearchPending)

func init() {
	RegisterMessageHook(MessageHook{Name: "menu", Order: 50, Run: menuHook})
	RegisterCallback("dl:", Callback{Run: dlCallback})
	for _, id := range []string{"newest", "popular", "top"} {
		id := id
		RegisterCommand(id, Command{Public: true, Run: func(ctx context.Context, b *Bot, c CmdContext) string {
			if !b.buttonOn(ctx, id) {
				return msgUnknownCommand
			}
			b.sendListKind(ctx, c.Chat, id)
			return ""
		}})
	}
	RegisterCommand("search", Command{Public: true, Run: func(ctx context.Context, b *Bot, c CmdContext) string {
		if !b.buttonOn(ctx, "search") {
			return msgUnknownCommand
		}
		if strings.TrimSpace(c.Rest) == "" {
			b.askSearch(ctx, c.Chat, c.User)
			return ""
		}
		b.runSearch(ctx, c.Chat, c.Rest)
		return ""
	}})
}

// buttonOn reads a menu button's switch.
func (b *Bot) buttonOn(ctx context.Context, id string) bool {
	return b.flag(ctx, texts.OnKey(id)) && b.buttonAllowed(ctx, id)
}

// buttonSwitch is the switch of a menu button; a button without one is only
// shown or hidden by the menu's own setting.
var buttonSwitch = map[string]string{
	"newest": switches.Lists, "popular": switches.Lists, "top": switches.Lists, "search": switches.Search,
	"help": switches.Help, "wallet": switches.Wallet, "series": switches.Series,
}

// buttonAllowed is whether the button's capability is switched on.
func (b *Bot) buttonAllowed(ctx context.Context, id string) bool {
	key, ok := buttonSwitch[id]
	return !ok || b.switchedOn(ctx, key)
}

type menuView struct {
	on      bool
	rows    [][]string
	byLabel map[string]string // label -> button id (shown buttons only)
}

func (b *Bot) loadMenu(ctx context.Context) menuView {
	keys := []string{texts.KeyMenuOn}
	for _, bt := range texts.Buttons {
		keys = append(keys, texts.LabelKey(bt.ID), texts.OnKey(bt.ID))
	}
	m := b.settingsMap(ctx, keys)
	val := func(k string) string {
		if v := m[k]; v != "" {
			return v
		}
		return texts.Default(k)
	}
	mv := menuView{on: val(texts.KeyMenuOn) == "1", byLabel: map[string]string{}}
	uploads := b.uploadsOn(ctx)
	// Lane H: the upload button exists only while uploads are switched on.
	shown := func(id string) bool {
		return val(texts.OnKey(id)) == "1" && b.buttonAllowed(ctx, id) && (id != "upload" || uploads) && (id != "wallet" || paySvc() != nil)
	}
	// The owner's arrangement of the keyboard, their own buttons among it.
	for _, row := range b.words.Rows(ctx, "welcome") {
		var line []string
		for _, bt := range row {
			id, declared := menuID(bt.Key)
			if declared && !shown(id) {
				continue
			}
			if declared {
				mv.byLabel[bt.Default] = id
			}
			line = append(line, bt.Default)
		}
		if len(line) > 0 {
			mv.rows = append(mv.rows, line)
		}
	}
	return mv
}

func init() {
	// Package A's shell asks for these on a non-admin /start, /help and the
	// «🏠 منوی اصلی» / «❓ راهنما» presses ("a:h", "a:help").
	RegisterUserHome(func(ctx context.Context, b *Bot, chat, _, _ int64) bool {
		b.SendUserHome(ctx, chat)
		return true
	})
	RegisterUserHelp(func(ctx context.Context, b *Bot, chat, _, editMsg int64) bool {
		b.sayHelp(ctx, chat, editMsg)
		return true
	})
}

// SendUserHome is the user's home (spec S30): the welcome (the renter's words,
// else «👋 سلام!» over the default), the renter's URL buttons under it and, when
// the menu is on, the menu keyboard. The /start of a person who is not an admin
// opens it.
func (b *Bot) SendUserHome(ctx context.Context, chat int64) {
	b.sendWelcome(ctx, chat)
}

// sendWelcome is /start: the welcome text, with the renter's URL buttons under
// it and, when the menu is on, the menu keyboard. A message carries one
// markup, so with both the keyboard comes on a short second message.
func (b *Bot) sendWelcome(ctx context.Context, chat int64) {
	if !b.switchedOn(ctx, switches.Welcome) {
		b.sendWithoutWelcome(ctx, chat)
		return
	}
	kb := b.startButtons(ctx)
	mv := b.loadMenu(ctx)
	ms, ok := b.menuSender()
	if !ok || !mv.on || len(mv.rows) == 0 {
		b.sayKey(ctx, chat, 0, "welcome", kb)
		return
	}
	withMenu := func(key string) error {
		return b.words.Say(ctx, chat, key, nil, func(html string) error {
			_, err := ms.SendMenu(ctx, chat, html, mv.rows)
			return err
		})
	}
	if kb == nil {
		if err := withMenu("welcome"); err != nil {
			b.log.Warn("send menu", "err", err)
			b.sayKey(ctx, chat, 0, "welcome", nil)
		}
		return
	}
	b.sayKey(ctx, chat, 0, "welcome", kb)
	if err := withMenu(texts.KeyMenuPrompt); err != nil {
		b.log.Warn("send menu", "err", err)
	}
}

// startButtons are the renter's links under the welcome (nil when none).
func (b *Bot) startButtons(ctx context.Context) *tg.InlineKeyboardMarkup {
	bs, _ := texts.ParseStartButtons(b.value(ctx, texts.KeyStartButtons), false)
	if len(bs) == 0 {
		return nil
	}
	kb := &tg.InlineKeyboardMarkup{}
	for _, sb := range bs {
		kb.InlineKeyboard = append(kb.InlineKeyboard, []tg.InlineKeyboardButton{{Text: sb.Label, URL: sb.URL}})
	}
	return kb
}

// sayHelp is S30b: «❓ راهنما» over the renter's help text, or the three steps.
func (b *Bot) sayHelp(ctx context.Context, chat, edit int64) int64 {
	if !b.switchedOn(ctx, switches.Help) {
		return b.replyID(ctx, chat, edit, lang.Own.FA("bot.feature_off"), nil)
	}
	return b.sayKey(ctx, chat, edit, texts.KeyHelp, nil)
}

// askSearch is S32u: the prompt, and the next message is the search phrase.
func (b *Bot) askSearch(ctx context.Context, chat, user int64) {
	b.setPending(ctx, user, pendingState{kind: pendingMenuSearch})
	b.sayKey(ctx, chat, 0, texts.KeySearchPrompt, rowsKB(b.cancelRow(ctx)))
}

func menuHook(ctx context.Context, b *Bot, m *tg.Message) bool {
	text := strings.TrimSpace(m.Text)
	if text == "" {
		return false
	}
	mv := b.loadMenu(ctx)
	if !mv.on {
		return false
	}
	id, ok := mv.byLabel[text]
	if !ok {
		return b.ownTyped(ctx, m.Chat.ID, m.From.ID, text)
	}
	b.menuAction(ctx, m.Chat.ID, m.From.ID, id)
	return true
}

func (b *Bot) menuAction(ctx context.Context, chat, user int64, id string) {
	switch id {
	case "newest", "popular", "top":
		b.sendListKind(ctx, chat, id)
	case "search":
		b.askSearch(ctx, chat, user)
	case "help":
		b.sayHelp(ctx, chat, 0)
	case "support":
		b.sayKey(ctx, chat, 0, texts.KeySupport, nil)
	case "upload":
		b.sayUploadPrompt(ctx, chat)
	case "wallet":
		b.showWallet(ctx, chat, 0, user)
	case "series":
		b.showSeriesList(ctx, chat, 0)
	}
}

// discoveryHidden is true when no list or search result may be shown: a
// mandatory library lock gates every code, so none is "ungated".
func (b *Bot) discoveryHidden(ctx context.Context) bool { return b.libraryGatesEverything(ctx) }

func (b *Bot) listKeyboard(ctx context.Context, items []store.Listed) *tg.InlineKeyboardMarkup {
	count := b.flag(ctx, texts.KeyShowCount)
	kb := &tg.InlineKeyboardMarkup{}
	for _, it := range items {
		data := "dl:" + it.Slug
		if len(data) > 64 {
			continue
		}
		label := strings.TrimSpace(it.Title)
		if label == "" {
			label = it.Slug
		}
		if utf8.RuneCountInString(label) > 40 {
			label = string([]rune(label)[:40]) + "…"
		}
		if count && it.Deliveries > 0 {
			label += " · " + ui.Int(int64(it.Deliveries))
		}
		kb.InlineKeyboard = append(kb.InlineKeyboard, []tg.InlineKeyboardButton{{Text: label, CallbackData: data}})
	}
	return kb
}

// pageTitle is «<b>🆕 جدیدترین‌ها</b>»: the renter's label for the list, with a
// list icon when they renamed it without one.
func pageTitle(label, fallbackIcon string) string {
	label = strings.TrimSpace(label)
	if r, _ := utf8.DecodeRuneInString(label); r != utf8.RuneError && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
		return "<b>" + html.EscapeString(label) + "</b>"
	}
	return "<b>" + fallbackIcon + " " + html.EscapeString(label) + "</b>"
}

func (b *Bot) sendListKind(ctx context.Context, chat int64, id string) {
	b.sendList(ctx, chat, store.ListKind(id))
}

func (b *Bot) sendList(ctx context.Context, chat int64, kind store.ListKind) {
	d, ok := b.disc()
	if !ok || b.discoveryHidden(ctx) {
		b.sayListEmpty(ctx, chat)
		return
	}
	items, err := d.ListUngated(ctx, kind, 10)
	if err != nil {
		b.log.Warn("list", "kind", kind, "err", err)
		b.sayKey(ctx, chat, 0, texts.KeyTryLater, nil)
		return
	}
	kb := b.listKeyboard(ctx, items)
	if len(kb.InlineKeyboard) == 0 {
		b.sayListEmpty(ctx, chat)
		return
	}
	header := pageTitle(b.label(ctx, texts.LabelKey(string(kind))), "🗂")
	b.replyID(ctx, chat, 0, header, kb)
}

func (b *Bot) sayListEmpty(ctx context.Context, chat int64) {
	b.sayKey(ctx, chat, 0, texts.KeyListEmpty, nil)
}

func (b *Bot) runSearch(ctx context.Context, chat int64, q string) {
	q = strings.TrimSpace(q)
	d, ok := b.disc()
	if !ok || b.discoveryHidden(ctx) {
		b.saySearchEmpty(ctx, chat)
		return
	}
	if utf8.RuneCountInString(q) < 2 {
		b.sayKey(ctx, chat, 0, "text.search_short", nil)
		return
	}
	items, err := d.SearchUngated(ctx, q, 10)
	if err != nil {
		b.log.Warn("search", "err", err)
		b.sayKey(ctx, chat, 0, texts.KeyTryLater, nil)
		return
	}
	kb := b.listKeyboard(ctx, items)
	if len(kb.InlineKeyboard) == 0 {
		b.saySearchEmpty(ctx, chat)
		return
	}
	b.sayKey(ctx, chat, 0, "search.results", kb, "query", q)
}

func (b *Bot) saySearchEmpty(ctx context.Context, chat int64) {
	b.sayKey(ctx, chat, 0, texts.KeySearchEmpty, nil)
}

// menuSearchPending is the user's next message after pressing "Search".
func menuSearchPending(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	text := strings.TrimSpace(m.Text)
	if text == "" {
		return false
	}
	// Pressing another menu button is navigation, not a search phrase.
	if mv := b.loadMenu(ctx); mv.on {
		_, isOwn := b.words.OwnPressed(ctx, text)
		if _, isLabel := mv.byLabel[text]; isLabel || isOwn {
			b.clearPending(ctx, m.From.ID)
			return false
		}
	}
	if utf8.RuneCountInString(text) < 2 {
		b.sayKey(ctx, m.Chat.ID, 0, "text.search_short", rowsKB(b.cancelRow(ctx))) // still waiting for a phrase
		return true
	}
	b.clearPending(ctx, m.From.ID)
	b.runSearch(ctx, m.Chat.ID, text)
	return true
}

// dlCallback is a list or search result being pressed: the full gate runs.
func dlCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	b.redeem(ctx, c.Chat, c.User, c.Arg, 0)
	return CallbackAnswer{}
}

// sendWithoutWelcome is /start while the welcome is switched off: the menu
// still arrives, and a bot without one says the welcome is off.
func (b *Bot) sendWithoutWelcome(ctx context.Context, chat int64) {
	mv := b.loadMenu(ctx)
	if ms, ok := b.menuSender(); ok && mv.on && len(mv.rows) > 0 {
		err := b.words.Say(ctx, chat, texts.KeyMenuPrompt, nil, func(html string) error {
			_, err := ms.SendMenu(ctx, chat, html, mv.rows)
			return err
		})
		if err == nil {
			return
		}
		b.log.Warn("menu without welcome", "err", err)
	}
	b.reply(ctx, chat, 0, lang.Own.FA("bot.feature_off"), nil)
}
