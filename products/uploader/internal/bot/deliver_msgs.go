package bot

import (
	"context"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/bottext"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// The user's side of a delivery (spec S40 to S49). Each message says what
// happened and what to do next, and carries the one button that does it.
//
// The words are declared texts (internal/botcopy): the renter's wording when
// they set one, else the default.

// sayKey sends (or edits into) a declared text with an optional keyboard; kv
// are its values as name, value pairs.
func (b *Bot) sayKey(ctx context.Context, chat, edit int64, key string, kb *tg.InlineKeyboardMarkup, kv ...string) int64 {
	vals := bottext.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		vals[kv[i]] = kv[i+1]
	}
	return b.say(ctx, chat, edit, key, vals, kb, "")
}

// rowsKB turns kit rows into a keyboard (nil when empty).
func rowsKB(rows ...[]ui.Btn) *tg.InlineKeyboardMarkup {
	s := ui.Screen{}
	s.AddRows(rows...)
	return s.Markup()
}

// faWait is a wait in the words people use: «چند ثانیه», «10 دقیقه», «2 ساعت».
func faWait(d time.Duration) string {
	if d < time.Minute {
		return "چند ثانیه"
	}
	return ui.Minutes(int(d.Minutes() + 0.5))
}

// supportBtn is the support button when the renter shows one.
func (b *Bot) supportBtn(ctx context.Context) []ui.Btn {
	if !b.buttonOn(ctx, "support") {
		return nil
	}
	return []ui.Btn{ui.Cb(b.label(ctx, texts.LabelKey("support")), "u:sp")}
}

func (b *Bot) cancelRow(ctx context.Context) []ui.Btn {
	return []ui.Btn{ui.Cb(b.label(ctx, "btn.cancel"), "u:x")}
}

// ── the individual messages ────────────────────────────────────────────────

// The «✅ عضو شدم» press answers its callback as soon as the answer is known:
// with the S40b toast when the person is still outside, silently when the files
// are about to go. handleCallback puts the closure in the context; whichever
// call comes first answers, the rest do nothing.
type ackKey struct{}

type ackFn func(text string)

func withAck(ctx context.Context, f ackFn) context.Context {
	return context.WithValue(ctx, ackKey{}, f)
}

func (b *Bot) ack(ctx context.Context, text string) {
	if f, ok := ctx.Value(ackKey{}).(ackFn); ok {
		f(text)
	}
}

// sayJoin is S40: the channels to join, two to a row, and «✅ عضو شدم».
func (b *Bot) sayJoin(ctx context.Context, chat, edit, user int64, chats []int64, optional []int64, slug code.Slug) {
	kb := b.joinKeyboard(ctx, chats, slug)
	b.addOptionalLocks(ctx, kb, optional) // optional locks are shown, never required
	insertAboveLast(kb, b.adRows(ctx, user, slug, optional))
	last := len(kb.InlineKeyboard) - 1
	var urls []tg.InlineKeyboardButton
	for _, row := range kb.InlineKeyboard[:last] {
		urls = append(urls, row...)
	}
	packed := &tg.InlineKeyboardMarkup{}
	for i := 0; i < len(urls); i += 2 {
		packed.InlineKeyboard = append(packed.InlineKeyboard, urls[i:min(i+2, len(urls))])
	}
	done := kb.InlineKeyboard[last]
	for i := range done {
		done[i].Style = ui.StylePrimary
	}
	packed.InlineKeyboard = append(packed.InlineKeyboard, done)
	if edit != 0 { // the press of «عضو شدم»: they are still outside (S40b)
		b.ack(ctx, b.word(ctx, "toast.still_outside"))
	}
	b.saw(ctx, user, b.sayKey(ctx, chat, edit, texts.KeyNotMember, packed), packed)
}

// sayPassword is S41: ask for the password, with a way out.
func (b *Bot) sayPassword(ctx context.Context, chat, edit int64) {
	b.sayKey(ctx, chat, edit, texts.KeyPassword, rowsKB(b.cancelRow(ctx)))
}

// sayWrongPassword is S41b.
func (b *Bot) sayWrongPassword(ctx context.Context, chat int64) {
	b.sayKey(ctx, chat, 0, texts.KeyWrongPassword, rowsKB(b.cancelRow(ctx)))
}

// sayLocked is S41c: too many wrong passwords, with the wait.
func (b *Bot) sayLocked(ctx context.Context, chat, edit int64, wait time.Duration) {
	b.sayKey(ctx, chat, edit, texts.KeyLocked, nil, "time", faWait(wait))
}

// sayNotFound is S46, with «🔍 جستجو» when the renter has search on.
func (b *Bot) sayNotFound(ctx context.Context, chat, edit int64) {
	var kb *tg.InlineKeyboardMarkup
	if b.buttonOn(ctx, "search") && !b.discoveryHidden(ctx) {
		kb = rowsKB([]ui.Btn{ui.Cb(b.label(ctx, texts.LabelKey("search")), "u:s")})
	}
	b.sayKey(ctx, chat, edit, texts.KeyNotFound, kb)
}

// saySupportable is a dead end (S43 expired, S44 cap) with the support button.
func (b *Bot) saySupportable(ctx context.Context, chat, edit int64, key string) {
	b.sayKey(ctx, chat, edit, key, rowsKB(b.supportBtn(ctx)))
}

// saySendFailed is S48: the files did not go, with a retry.
func (b *Bot) saySendFailed(ctx context.Context, chat int64, slug code.Slug) {
	var rows [][]ui.Btn
	if data := "dl:" + string(slug); len(data) <= 64 {
		rows = append(rows, []ui.Btn{ui.Cb(b.label(ctx, "btn.retry"), data)})
	}
	b.sayKey(ctx, chat, 0, texts.KeySendFailed, rowsKB(rows...))
}

// ── u: the user's own buttons ──────────────────────────────────────────────

func init() {
	RegisterCallback("u:", Callback{Run: userCallback})
}

// userCallback serves the buttons the delivery messages and the user screens
// carry: u:s search, u:n|p|t lists, u:sp support, u:h help, u:up upload,
// u:m home, u:x cancel.
func userCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	switch c.Arg {
	case "x":
		b.clearPending(ctx, c.User)
		b.sayKey(ctx, c.Chat, c.MessageID, "text.cancelled_button", nil)
	case "m":
		b.SendUserHome(ctx, c.Chat)
	case "h":
		b.sayHelp(ctx, c.Chat, 0)
	case "sp":
		if b.buttonOn(ctx, "support") {
			b.sayKey(ctx, c.Chat, 0, texts.KeySupport, nil)
		}
	case "s":
		if b.buttonOn(ctx, "search") {
			b.askSearch(ctx, c.Chat, c.User)
		}
	case "n", "p", "t":
		id := map[string]string{"n": "newest", "p": "popular", "t": "top"}[c.Arg]
		if b.buttonOn(ctx, id) {
			b.sendListKind(ctx, c.Chat, id)
		}
	case "up":
		if b.uploadsOn(ctx) {
			b.sayUploadPrompt(ctx, c.Chat)
		}
	}
	return CallbackAnswer{}
}
