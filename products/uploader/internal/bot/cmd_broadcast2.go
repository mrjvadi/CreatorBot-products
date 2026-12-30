package bot

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// /bc: broadcasts beyond plain text (Lane E).
//
//	/bc copy [pin] [del=N]          then send the message; it is copied to everyone
//	/bc forward [pin] [del=N]       same, shown as forwarded
//	/bc code <code> [pin] [del=N]   deliver a code's files to everyone
//	/bc text [pin] [html] [del=N] <text>
//	/bc status [id] | list | stop <id> | del <id> | cancel
//
// copy and forward need a Telegram message, which exists only once the admin
// has sent it to the bot. The draft is a row (status "awaiting"), not chat
// state, so the panel can open one too and the bot picks the message up the
// same way; it times out after store.DraftTTL so it stops swallowing what the
// admin types.

func init() {
	RegisterCommand("bc", Command{Perm: admin.Broadcast, Run: cmdBC})
	RegisterCallback("bc:", Callback{Perm: admin.Broadcast, Run: bcCallback})
	RegisterMessageHook(MessageHook{Name: "broadcast-draft", Order: 40, Run: bcDraftHook})
}

// bcCmdStore is what the commands need beyond the core store.
type bcCmdStore interface {
	bcRunStore
	Broadcasts(ctx context.Context, limit int) ([]store.Broadcast, error)
	CancelBroadcast(ctx context.Context, id int64) error
	PauseBroadcast(ctx context.Context, id int64) error
	ResumeBroadcast(ctx context.Context, id int64) error
	ConfirmBroadcast(ctx context.Context, id int64) (store.Broadcast, error)
	AttachBroadcastSource(ctx context.Context, admin, chatID, messageID int64, preview string) (store.Broadcast, error)
	CancelDrafts(ctx context.Context, admin int64) (int, error)
	RequestBroadcastDelete(ctx context.Context, id int64) (int, error)
}

func cmdBC(ctx context.Context, b *Bot, c CmdContext) string {
	bs, ok := storeAs[bcCmdStore](b)
	if !ok {
		return msgNoSuchCommandHere
	}
	if len(c.Args) == 0 {
		b.openBroadcast(ctx, c.Chat, "bc:h") // no arguments: the page, not a usage text
		return ""
	}
	sub, rest := strings.ToLower(c.Args[0]), strings.TrimSpace(strings.TrimPrefix(c.Rest, c.Args[0]))
	if (sub == "copy" || sub == "forward" || sub == "code" || sub == "text") && !b.broadcastOn(ctx) {
		return msgBroadcastOff
	}
	switch sub {
	case "copy", "forward":
		f, _, bad := parseBCFlags(rest)
		if bad != "" {
			return bad
		}
		kind := store.KindCopy
		if sub == "forward" {
			kind = store.KindForward
		}
		bc, err := b.store.CreateBroadcast(ctx, store.Broadcast{Kind: kind, Status: store.BroadcastAwaiting, Pin: f.pin,
			AutoDeleteAfter: f.del, ButtonTitle: f.btnTitle, ButtonURL: f.btnURL, CreatedBy: c.User})
		if err != nil {
			return bcInvalid(err)
		}
		return fmt.Sprintf("پیش‌نویس %d ساخته شد. حالا همان پیامی را که می‌خواهید برای همه برود (متن، عکس، فایل، هر چیزی) همین‌جا بفرستید. تا %d دقیقه فرصت دارید؛ انصراف: /bc cancel",
			bc.ID, int(store.DraftTTL/time.Minute))

	case "code":
		f, left, bad := parseBCFlags(rest)
		if bad != "" {
			return bad
		}
		if left == "" {
			return "استفاده: /bc code «کد» [pin] [del=N]"
		}
		slugText, _ := popWord(left)
		cd, msg := b.loadCode(ctx, slugText)
		if msg != "" {
			return msg
		}
		if why := cd.BroadcastBlocker(b.fingerprint, b.now(), b.sharedArchiveEnabled(ctx)); why != "" {
			return bcBlockedText(why)
		}
		bc, err := b.store.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindCode, Status: store.BroadcastReady, Text: cd.Title,
			CodeID: string(cd.ID), Pin: f.pin, AutoDeleteAfter: f.del, ButtonTitle: f.btnTitle, ButtonURL: f.btnURL, CreatedBy: c.User})
		if err != nil {
			return bcInvalid(err)
		}
		b.askBroadcastConfirm(ctx, c.Chat, bc)
		return ""

	case "text":
		f, left, bad := parseBCFlags(rest)
		if bad != "" {
			return bad
		}
		if left == "" {
			return "استفاده: /bc text [pin] [html] [del=N] «متن»"
		}
		bc, err := b.store.CreateBroadcast(ctx, store.Broadcast{Kind: store.KindText, Status: store.BroadcastReady, Text: left, Pin: f.pin,
			ParseHTML: f.html, AutoDeleteAfter: f.del, ButtonTitle: f.btnTitle, ButtonURL: f.btnURL, CreatedBy: c.User})
		if err != nil {
			return bcInvalid(err)
		}
		b.askBroadcastConfirm(ctx, c.Chat, bc)
		return ""

	case "status":
		bc, ok := bcPick(ctx, bs, rest)
		if !ok {
			return "پیام همگانی‌ای پیدا نشد."
		}
		if bc.Draft() {
			b.Render(ctx, c.Chat, 0, b.bcPreviewScreen(ctx, bc))
		} else {
			b.Render(ctx, c.Chat, 0, b.bcStatusScreen(bc))
		}
		return ""

	case "list":
		b.openBroadcast(ctx, c.Chat, "bc:list")
		return ""

	case "stop":
		id, ok := parseBCID(rest)
		if !ok {
			return "استفاده: /bc stop «شماره»"
		}
		if err := bs.CancelBroadcast(ctx, id); err != nil {
			return "این پیام همگانی در جریان نیست."
		}
		return fmt.Sprintf("پیام همگانی %d متوقف شد. پیام‌های ارسال‌شده می‌مانند.", id)

	case "del":
		id, ok := parseBCID(rest)
		if !ok {
			return "استفاده: /bc del «شماره»"
		}
		bc, err := bs.Broadcast(ctx, id)
		if err != nil || bc.Draft() {
			return "پیام همگانی‌ای با این شماره پیدا نشد."
		}
		b.Render(ctx, c.Chat, 0, ui.ConfirmDanger("🗑", "حذف پیام‌ها",
			"همهٔ پیام‌های ارسال‌شدهٔ این پیام همگانی از چت کاربران حذف شود؟ تلگرام فقط پیام‌های کمتر از 48 ساعت را اجازهٔ حذف می‌دهد.",
			"", "🗑 بله، حذف شود", ui.D("bc", "dely", bcID(bc.ID)), ui.D("bc", "back", bcID(bc.ID))))
		return ""

	case "cancel":
		n, _ := bs.CancelDrafts(ctx, c.User)
		if n == 0 {
			return "پیش‌نویسی در انتظار نیست."
		}
		return "پیش‌نویس لغو شد."
	}
	b.openBroadcast(ctx, c.Chat, "bc:h")
	return ""
}

// openBroadcast presses a bc: page for a command with no (or unknown)
// arguments, so the shortcut and the button are the same code.
func (b *Bot) openBroadcast(ctx context.Context, chat int64, data string) {
	b.routeShortcut(ctx, chat, data)
}

const msgNoSuchCommandHere = "دستور ناشناخته است."

const msgBroadcastOff = "پیام همگانی خاموش است؛ مالک می‌تواند از پنل روشنش کند."

// ── draft capture ───────────────────────────────────────────────────────────

// bcDraftHook takes the admin's next message for a copy/forward draft that is
// waiting for it. Anyone else, or an admin with no draft waiting, falls
// through to the normal path (a code typed by an admin is still a code).
func bcDraftHook(ctx context.Context, b *Bot, m *tg.Message) bool {
	bs, ok := storeAs[bcCmdStore](b)
	if !ok || m.From == nil {
		return false
	}
	a, err := b.store.Admin(ctx, m.From.ID)
	if err != nil || !a.Can(admin.Broadcast) {
		return false
	}
	preview := strings.TrimSpace(m.Text)
	if preview == "" {
		preview = strings.TrimSpace(m.Caption)
	}
	if preview == "" {
		preview = "[رسانه]"
	}
	bc, err := bs.AttachBroadcastSource(ctx, m.From.ID, m.Chat.ID, m.MessageID, preview)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			b.log.Warn("attach broadcast source", "err", err)
		}
		return false
	}
	b.askBroadcastConfirm(ctx, m.Chat.ID, bc)
	return true
}

// ── text ────────────────────────────────────────────────────────────────────

func bcKindName(k string) string {
	switch k {
	case store.KindCopy:
		return "کپی"
	case store.KindForward:
		return "فوروارد"
	case store.KindCode:
		return "کد"
	}
	return "متن"
}

func bcStatusName(s string) string {
	switch s {
	case store.BroadcastAwaiting:
		return "منتظر پیام شما"
	case store.BroadcastReady:
		return "منتظر تأیید"
	case store.BroadcastQueued:
		return "در صف"
	case store.BroadcastRunning:
		return "در حال ارسال"
	case store.BroadcastPaused:
		return "مکث"
	case store.BroadcastDone:
		return "تمام شد"
	case store.BroadcastFailed:
		return "ناموفق"
	}
	return "متوقف شد"
}

func bcShort(bc store.Broadcast) string {
	s := bc.Text
	if bc.Kind == store.KindCode && bc.CodeSlug != "" {
		s = bc.CodeSlug + " — " + bc.Text
	}
	r := []rune(s)
	if len(r) > 80 {
		s = string(r[:80]) + "…"
	}
	return s
}

func bcOptionsText(bc store.Broadcast) string {
	var parts []string
	if bc.Pin {
		parts = append(parts, "سنجاق می‌شود")
	}
	if bc.AutoDeleteAfter > 0 {
		parts = append(parts, fmt.Sprintf("بعد از %d دقیقه حذف می‌شود", int(bc.AutoDeleteAfter/time.Minute)))
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, "، ") + ")"
}

func bcErrorFa(e string) string {
	switch {
	case e == "unreachable":
		return "تلگرام در دسترس نیست؛ بعداً ادامه بدهید"
	case e == "unauthorized":
		return "تلگرام توکن ربات را نمی‌پذیرد"
	case strings.Contains(e, "no longer exists"):
		return "پیام منبع در تلگرام حذف شده است"
	case strings.Contains(e, "code was deleted"):
		return "کد حذف شده است"
	case strings.Contains(e, "can no longer be sent"):
		return "یکی از فایل‌های کد دیگر قابل ارسال نیست"
	case strings.HasPrefix(e, "the code cannot be broadcast"):
		return "این کد دیگر قابل ارسال همگانی نیست"
	}
	return e
}

func bcBlockedText(why string) string {
	switch why {
	case code.BlockDisabled:
		return "این کد غیرفعال است."
	case code.BlockExpired:
		return "این کد منقضی شده است."
	case code.BlockEmpty:
		return "این کد هنوز فایلی ندارد."
	case code.BlockPassword:
		return "این کد رمز دارد؛ پخش همگانی آن رمز را دور می‌زند، پس مجاز نیست."
	case code.BlockLocks:
		return "این کد قفل عضویت دارد؛ پخش همگانی آن قفل را دور می‌زند، پس مجاز نیست."
	case code.BlockEntitlement:
		return "این کد اشتراکی است؛ پخش همگانی آن مجاز نیست."
	case code.BlockArchive:
		return "آرشیو مشترک خاموش است؛ کدهای آن پخش همگانی نمی‌شوند."
	case code.BlockStale:
		return "فایل‌های این کد با توکن دیگری آپلود شده‌اند و ارسال نمی‌شوند؛ دوباره آپلود کنید."
	}
	return "این کد قابل ارسال همگانی نیست."
}

func bcInvalid(err error) string {
	return "ثبت نشد: " + strings.TrimSuffix(err.Error(), ": "+store.ErrInvalid.Error())
}

// ── parsing ─────────────────────────────────────────────────────────────────

type bcFlags struct {
	pin, html        bool
	del              time.Duration
	btnTitle, btnURL string
}

// parseBCFlags reads the leading option words (pin, html, del=N) and returns
// what is left, untouched. bad is a reply when an option is malformed.
func parseBCFlags(s string) (f bcFlags, left, bad string) {
	left = strings.TrimSpace(s)
	for {
		w, rest := popWord(left)
		switch {
		case strings.EqualFold(w, "pin"):
			f.pin = true
		case strings.EqualFold(w, "html"):
			f.html = true
		case strings.HasPrefix(strings.ToLower(w), "del="):
			n, err := strconv.Atoi(w[4:])
			if err != nil || n < 0 || n > 2880 {
				return f, "", "del=N: N دقیقه است، بین 0 و 2880."
			}
			f.del = time.Duration(n) * time.Minute
		case strings.HasPrefix(strings.ToLower(w), "btn="):
			// btn=Our_channel|https://t.me/x : underscores are spaces in the title.
			title, url, ok := strings.Cut(w[4:], "|")
			if !ok || title == "" || url == "" {
				return f, "", "btn=عنوان|لینک — مثلاً btn=کانال_ما|https://t.me/x"
			}
			f.btnTitle, f.btnURL = strings.ReplaceAll(title, "_", " "), url
		default:
			return f, left, ""
		}
		left = rest
	}
}

// popWord splits off the first whitespace-separated word, keeping the rest
// (and its line breaks) as typed.
func popWord(s string) (word, rest string) {
	s = strings.TrimSpace(s)
	i := strings.IndexAny(s, " \t\r\n")
	if i < 0 {
		return s, ""
	}
	return s[:i], strings.TrimSpace(s[i:])
}

func parseBCID(s string) (int64, bool) {
	w, _ := popWord(s)
	id, err := strconv.ParseInt(strings.TrimPrefix(w, "#"), 10, 64)
	return id, err == nil && id > 0
}

// bcPick finds the broadcast a /bc status names, or the newest one.
func bcPick(ctx context.Context, bs bcCmdStore, arg string) (store.Broadcast, bool) {
	if strings.TrimSpace(arg) == "" {
		list, err := bs.Broadcasts(ctx, 1)
		if err != nil || len(list) == 0 {
			return store.Broadcast{}, false
		}
		return list[0], true
	}
	id, ok := parseBCID(arg)
	if !ok {
		return store.Broadcast{}, false
	}
	bc, err := bs.Broadcast(ctx, id)
	return bc, err == nil
}
