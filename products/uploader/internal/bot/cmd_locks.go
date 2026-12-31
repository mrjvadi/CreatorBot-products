package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/plantype"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/lockverify"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// /gl: the lock library (instance-wide locks). "gl" is "global lock".
//
//	/gl ls                                  list, with usage and cap progress
//	/gl add <@username|chat_id|link>        add a channel or group (verifies admin)
//	        [optional|mandatory] [cap=N]
//	/gl add                                 then send a forwarded post or @username
//	/gl link <https-link> <title>           a plain button (never blocks)
//	/gl rm <id>                             remove (asks first)
//	/gl on|off <id>                         switch
//	/gl mode <id> mandatory|optional
//	/gl cap <id> <N|off>
//	/gl reset <id>                          restart the join count from now
//	/gl title <id> <text>      /gl url <id> <link>
//	/gl notice on|off                       tell people who leave a lock chat
//
// Every action here is also in the panel (pages/locks).

var pendingGLAdd = RegisterPending("gl_add", glAddPending)

func init() {
	RegisterCommand("gl", Command{Perm: admin.ManageSettings, Run: cmdGL})
	RegisterCallback("gl:", Callback{Perm: admin.ManageSettings, Run: glCallback})
}

func usageGL() string {
	return html.EscapeString(strings.Join([]string{
		"قفل‌های همه‌ی کدها (کتابخانه‌ی قفل):",
		"/gl ls — فهرست",
		"/gl add «@username|chat_id|لینک t.me» [اجباری|اختیاری] [cap=N] — افزودن کانال یا گروه",
		"/gl add — بعد یک پست فوروارد‌شده از کانال یا @username بفرستید",
		"/gl link «لینک» «عنوان» — دکمه‌ی لینک (هیچ‌وقت اجباری نیست)",
		"/gl rm «شناسه» — حذف",
		"/gl on|off «شناسه» — روشن/خاموش",
		"/gl mode «شناسه» mandatory|optional — اجباری/اختیاری",
		"/gl cap «شناسه» «تعداد|off» — سقف عضو",
		"/gl reset «شناسه» — شمارش اعضا از الان",
		"/gl title «شناسه» «متن»  و  /gl url «شناسه» «لینک»",
		"/gl notice on|off — پیام به کسی که از کانال خارج شد",
	}, "\n"))
}

func cmdGL(ctx context.Context, b *Bot, c CmdContext) string {
	ls, ok := b.locks()
	if !ok {
		return msgGLUnavailable
	}
	if len(c.Args) == 0 {
		b.Render(ctx, c.Chat, 0, b.glListScreen(ctx, 0))
		return ""
	}
	sub, args := strings.ToLower(c.Args[0]), c.Args[1:]
	switch sub {
	case "ls", "list":
		b.Render(ctx, c.Chat, 0, b.glListScreen(ctx, 0))
		return ""
	case "add":
		return b.glAdd(ctx, ls, c, args)
	case "link":
		return b.glLink(ctx, ls, c.User, args)
	case "rm", "del":
		return b.glAskRemove(ctx, ls, c.Chat, args)
	case "on", "off":
		return b.glSwitch(ctx, ls, args, sub == "on")
	case "mode":
		return b.glMode(ctx, ls, args)
	case "cap":
		return b.glCap(ctx, ls, args)
	case "reset":
		return b.glReset(ctx, ls, args)
	case "title":
		return b.glText(ctx, ls, args, true)
	case "url":
		return b.glText(ctx, ls, args, false)
	case "notice":
		return b.glNotice(ctx, args)
	}
	return usageGL()
}

// ── list ───────────────────────────────────────────────────────────────────

func (b *Bot) glList(ctx context.Context, ls lockStore) string {
	locks, err := ls.LockLibrary(ctx)
	if err != nil {
		b.log.Error("list locks", "err", err)
		return msgTryLater
	}
	if len(locks) == 0 {
		return "هنوز قفلی در کتابخانه نیست. با /gl add یکی اضافه کنید."
	}
	chats := make([]int64, 0, len(locks))
	for _, l := range locks {
		if l.Kind == forcejoin.KindChat {
			chats = append(chats, l.ChatID)
		}
	}
	usage, _ := ls.UsageCounts(ctx, chats)
	joins, _ := ls.LockJoins(ctx)
	var sb strings.Builder
	fmt.Fprintf(&sb, "<b>قفل‌ها (%d)</b>\n", len(locks))
	for _, l := range locks {
		fmt.Fprintf(&sb, "\n<b>#%d</b> %s — %s", l.ID, html.EscapeString(lockName(l)), modeFa(l))
		switch {
		case l.Active:
			sb.WriteString(" — روشن")
		case l.OffReason == forcejoin.OffCap:
			sb.WriteString(" — خاموش (سقف پر شد)")
		default:
			sb.WriteString(" — خاموش")
		}
		if l.Kind == forcejoin.KindChat {
			fmt.Fprintf(&sb, "\nچت: <code>%d</code>", l.ChatID)
			if l.MemberCap > 0 {
				fmt.Fprintf(&sb, " — عضو جدید: %d از %d", joins[l.ID], l.MemberCap)
			} else {
				fmt.Fprintf(&sb, " — عضو جدید: %d", joins[l.ID])
			}
			fmt.Fprintf(&sb, " — کدهای دارای این قفل: %d", usage[l.ChatID])
		} else {
			fmt.Fprintf(&sb, "\nلینک: %s", html.EscapeString(l.URL))
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func modeFa(l forcejoin.Lock) string {
	if l.Kind == forcejoin.KindLink {
		return "لینک"
	}
	if l.Mode == forcejoin.Optional {
		return "اختیاری"
	}
	return "اجباری"
}

// ── add ────────────────────────────────────────────────────────────────────

// glAddOpts are the words after the reference.
type glAddOpts struct {
	mode forcejoin.Mode
	cap  int
}

func parseGLOpts(words []string) (glAddOpts, error) {
	o := glAddOpts{mode: forcejoin.Mandatory}
	for _, w := range words {
		lw := strings.ToLower(w)
		switch {
		case lw == "optional" || w == "اختیاری":
			o.mode = forcejoin.Optional
		case lw == "mandatory" || w == "اجباری":
			o.mode = forcejoin.Mandatory
		case strings.HasPrefix(lw, "cap=") || strings.HasPrefix(w, "سقف="):
			n, err := strconv.Atoi(w[strings.IndexByte(w, '=')+1:])
			if err != nil || n < 1 {
				return o, errors.New("سقف باید عددی بزرگ‌تر از صفر باشد.")
			}
			o.cap = n
		default:
			return o, fmt.Errorf("نامفهوم: %s", html.EscapeString(w))
		}
	}
	return o, nil
}

func (b *Bot) glAdd(ctx context.Context, ls lockStore, c CmdContext, args []string) string {
	if len(args) == 0 {
		b.AskInput(ctx, inLockAdd, c.Chat, c.User, 0, "gl:l", nil)
		return ""
	}
	opts, err := parseGLOpts(args[1:])
	if err != nil {
		return err.Error()
	}
	ref, ok := forcejoin.ParseRef(args[0])
	if !ok {
		return msgGLBadRef
	}
	return b.glSaveChat(ctx, ls, c.User, ref, tg.Chat{}, opts)
}

// glSaveChat verifies the chat (by ref, or the chat already in hand from a
// forward) and saves it.
func (b *Bot) glSaveChat(ctx context.Context, ls lockStore, by int64, ref string, chat tg.Chat, o glAddOpts) string {
	l, msg := b.glSave(ctx, ls, by, ref, chat, o)
	if msg != "" {
		return msg
	}
	out := fmt.Sprintf("قفل #%d ذخیره شد: %s — %s", l.ID, html.EscapeString(lockName(l)), modeFa(l))
	if l.MemberCap > 0 {
		out += fmt.Sprintf(" — سقف %d عضو", l.MemberCap)
	}
	if l.URL == "" {
		out += fmt.Sprintf("\n⚠️ لینک عضویتی نداریم؛ با /gl url %d «لینک» بدهید.", l.ID)
	}
	return out
}

// glSave verifies the chat (by ref, or the chat already in hand from a
// forward) and stores it as a lock. msg, when set, says why it did not work.
func (b *Bot) glSave(ctx context.Context, ls lockStore, by int64, ref string, chat tg.Chat, o glAddOpts) (forcejoin.Lock, string) {
	if o.mode == forcejoin.Mandatory && !plantype.Gate(plantype.Shared().Plan()) {
		return forcejoin.Lock{}, "در پلن پولی عضویت اجباری استفاده نمی‌شود."
	}
	api, ok := b.tg.(lockverify.API)
	if !ok {
		return forcejoin.Lock{}, msgGLUnavailable
	}
	var (
		res lockverify.Result
		err error
	)
	if chat.ID != 0 {
		res, err = lockverify.VerifyChatVia(ctx, api, b.members, chat)
	} else {
		res, err = lockverify.VerifyVia(ctx, api, b.members, ref)
	}
	if err != nil {
		return forcejoin.Lock{}, b.glVerifyMessage(err)
	}
	l, err := ls.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindChat, Mode: o.mode, ChatID: res.ChatID,
		Title: res.Title, URL: res.URL, MemberCap: o.cap, CreatedBy: by})
	if err != nil {
		b.log.Error("save lock", "chat", res.ChatID, "err", err)
		return forcejoin.Lock{}, msgTryLater
	}
	return l, ""
}

func (b *Bot) glVerifyMessage(err error) string {
	switch {
	case errors.Is(err, lockverify.ErrNoSuchChat):
		return "چنین کانال یا گروهی پیدا نشد. اگر خصوصی است، ربات را ادمین کنید و پستی از آن فوروارد کنید."
	case errors.Is(err, lockverify.ErrNotAGroupOrChannel):
		return "این یک کانال یا گروه نیست."
	case errors.Is(err, lockverify.ErrBotNotAdmin):
		return "ربات ادمین این کانال یا گروه نیست و ربات ممبر هم آن را نمی‌بیند. اول ربات (یا ربات ممبر) را ادمین کنید و دوباره امتحان کنید."
	}
	b.log.Warn("verify lock chat", "err", err)
	return msgTryLater
}

// glAddPending is the second half of "/gl add" with no arguments: a forwarded
// channel post, or an @username, or a chat id.
func glAddPending(ctx context.Context, b *Bot, m *tg.Message, st pendingState) bool {
	ls, ok := b.locks()
	if !ok {
		b.clearPending(ctx, m.From.ID)
		return false
	}
	var out string
	switch {
	case m.ForwardFromChat != nil:
		out = b.glSaveChat(ctx, ls, m.From.ID, "", *m.ForwardFromChat, glAddOpts{mode: forcejoin.Mandatory})
	case strings.TrimSpace(m.Text) != "":
		ref, ok := forcejoin.ParseRef(strings.Fields(m.Text)[0])
		if !ok {
			b.setPending(ctx, m.From.ID, st) // let them try again
			b.reply(ctx, m.Chat.ID, 0, msgGLBadRef, nil)
			return true
		}
		out = b.glSaveChat(ctx, ls, m.From.ID, ref, tg.Chat{}, glAddOpts{mode: forcejoin.Mandatory})
	default:
		return false
	}
	b.clearPending(ctx, m.From.ID)
	b.reply(ctx, m.Chat.ID, 0, out, nil)
	return true
}

func (b *Bot) glLink(ctx context.Context, ls lockStore, by int64, args []string) string {
	if len(args) < 2 {
		return "استفاده: /gl link " + html.EscapeString("«لینک» «عنوان»")
	}
	l, err := ls.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindLink, Mode: forcejoin.Optional, URL: args[0],
		Title: strings.Join(args[1:], " "), CreatedBy: by})
	if err != nil {
		return b.glStoreError(err)
	}
	return fmt.Sprintf("دکمه‌ی لینک #%d ذخیره شد (فقط نمایش داده می‌شود، اجباری نیست).", l.ID)
}

// ── change ─────────────────────────────────────────────────────────────────

func (b *Bot) glID(args []string, n int, usage string) (int64, bool, string) {
	if len(args) != n {
		return 0, false, "استفاده: " + html.EscapeString(usage)
	}
	id, err := strconv.ParseInt(strings.TrimPrefix(args[0], "#"), 10, 64)
	if err != nil || id <= 0 {
		return 0, false, "شناسه‌ی قفل باید عدد باشد (از /gl ls ببینید)."
	}
	return id, true, ""
}

func (b *Bot) glStoreError(err error) string {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return "قفلی با این شناسه نیست."
	case errors.Is(err, store.ErrLockCapReached):
		return "سقف عضو پر است. اول سقف را بالا ببرید (/gl cap) یا شمارش را از نو شروع کنید (/gl reset)."
	case errors.Is(err, store.ErrInvalid):
		return html.EscapeString(strings.TrimSuffix(err.Error(), ": invalid"))
	}
	b.log.Error("lock change", "err", err)
	return msgTryLater
}

func (b *Bot) glSwitch(ctx context.Context, ls lockStore, args []string, on bool) string {
	id, ok, msg := b.glID(args, 1, "/gl on|off «شناسه»")
	if !ok {
		return msg
	}
	if _, err := ls.PatchLock(ctx, id, store.LockPatch{Active: &on}); err != nil {
		return b.glStoreError(err)
	}
	if on {
		return "قفل روشن شد."
	}
	return "قفل خاموش شد."
}

func (b *Bot) glMode(ctx context.Context, ls lockStore, args []string) string {
	if len(args) != 2 {
		return "استفاده: /gl mode " + html.EscapeString("«شناسه»") + " mandatory|optional"
	}
	id, ok, msg := b.glID(args[:1], 1, "")
	if !ok {
		return msg
	}
	var mode forcejoin.Mode
	switch strings.ToLower(args[1]) {
	case "mandatory", "اجباری":
		mode = forcejoin.Mandatory
	case "optional", "اختیاری":
		mode = forcejoin.Optional
	default:
		return "حالت باید mandatory (اجباری) یا optional (اختیاری) باشد."
	}
	if _, err := ls.PatchLock(ctx, id, store.LockPatch{Mode: &mode}); err != nil {
		return b.glStoreError(err)
	}
	return "حالت قفل تغییر کرد."
}

func (b *Bot) glCap(ctx context.Context, ls lockStore, args []string) string {
	if len(args) != 2 {
		return "استفاده: /gl cap " + html.EscapeString("«شناسه»") + " " + html.EscapeString("«تعداد|off»")
	}
	id, ok, msg := b.glID(args[:1], 1, "")
	if !ok {
		return msg
	}
	n := 0
	if strings.ToLower(args[1]) != "off" && args[1] != "0" {
		v, err := strconv.Atoi(args[1])
		if err != nil || v < 1 {
			return "تعداد باید عددی بزرگ‌تر از صفر باشد، یا off."
		}
		n = v
	}
	if _, err := ls.PatchLock(ctx, id, store.LockPatch{MemberCap: &n}); err != nil {
		return b.glStoreError(err)
	}
	if n == 0 {
		return "سقف برداشته شد."
	}
	return fmt.Sprintf("سقف روی %d عضو تنظیم شد.", n)
}

func (b *Bot) glReset(ctx context.Context, ls lockStore, args []string) string {
	id, ok, msg := b.glID(args, 1, "/gl reset «شناسه»")
	if !ok {
		return msg
	}
	if _, err := ls.PatchLock(ctx, id, store.LockPatch{ResetProgress: true}); err != nil {
		return b.glStoreError(err)
	}
	return "شمارش اعضای جدید از الان شروع شد."
}

func (b *Bot) glText(ctx context.Context, ls lockStore, args []string, title bool) string {
	usage := "/gl url «شناسه» «لینک»"
	if title {
		usage = "/gl title «شناسه» «متن»"
	}
	if len(args) < 2 {
		return "استفاده: " + html.EscapeString(usage)
	}
	id, ok, msg := b.glID(args[:1], 1, usage)
	if !ok {
		return msg
	}
	v := strings.Join(args[1:], " ")
	p := store.LockPatch{URL: &v}
	if title {
		p = store.LockPatch{Title: &v}
	}
	if _, err := ls.PatchLock(ctx, id, p); err != nil {
		return b.glStoreError(err)
	}
	return "ذخیره شد."
}

func (b *Bot) glNotice(ctx context.Context, args []string) string {
	if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
		return "استفاده: /gl notice on|off"
	}
	v := "1"
	if args[0] == "off" {
		v = "0"
	}
	if err := b.store.SetSetting(ctx, store.SettingLeaveNotice, v); err != nil {
		b.log.Error("set leave notice", "err", err)
		return msgTryLater
	}
	if v == "1" {
		return "پیام خروج روشن شد: کسی که از کانال قفل خارج شود یادآوری می‌گیرد."
	}
	return "پیام خروج خاموش شد."
}

// ── remove, with a question first ──────────────────────────────────────────

func (b *Bot) glAskRemove(ctx context.Context, ls lockStore, chat int64, args []string) string {
	id, ok, msg := b.glID(args, 1, "/gl rm «شناسه»")
	if !ok {
		return msg
	}
	l, err := ls.Lock(ctx, id)
	if err != nil {
		return b.glStoreError(err)
	}
	b.Render(ctx, chat, 0, glDeleteAsk(id, l))
	return ""
}

func glDeleteAsk(id int64, l forcejoin.Lock) ui.Screen {
	n := strconv.FormatInt(id, 10)
	return ui.ConfirmDanger("🗑", "حذف قفل", "قفل «"+html.EscapeString(lockName(l))+"» حذف می‌شود. آمار عضویت‌ها می‌ماند.", "",
		"🗑 بله، حذف شود", "gl:y"+n, "gl:o:"+n)
}

func glCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	ls, ok := b.locks()
	if !ok {
		return CallbackAnswer{Text: msgGLUnavailable, Alert: true}
	}
	switch {
	case c.Arg == "n":
		b.Render(ctx, c.Chat, c.MessageID, cancelledScreen())
	case strings.HasPrefix(c.Arg, "y"):
		id, err := strconv.ParseInt(c.Arg[1:], 10, 64)
		if err != nil {
			return CallbackAnswer{}
		}
		if err := ls.DeleteLock(ctx, id); err != nil {
			b.Render(ctx, c.Chat, c.MessageID, noteScreen("⚠️", "قفل حذف نشد", html.EscapeString(plainText(b.glStoreError(err))), []ui.Btn{ui.Cb("🔒 قفل‌ها", "gl:l")}))
			return CallbackAnswer{}
		}
		b.Render(ctx, c.Chat, c.MessageID, noteScreen("✅", "قفل حذف شد", "قفل از کتابخانه برداشته شد.", []ui.Btn{ui.Cb("🔒 قفل‌ها", "gl:l")}))
		return CallbackAnswer{Text: "🗑 قفل حذف شد"}
	default:
		return glMenu(ctx, b, c, ls, strings.Split(c.Arg, ":"))
	}
	return CallbackAnswer{}
}

const (
	msgGLUnavailable = "کتابخانه‌ی قفل در این نسخه فعال نیست."
	msgGLBadRef      = "این نه @username است، نه شناسه‌ی چت و نه لینک t.me عمومی. لینک دعوت خصوصی (+...) را نمی‌شود شناخت؛ پستی از کانال فوروارد کنید."
	msgGLAddAsk      = "یک پست از کانال یا گروه را اینجا فوروارد کنید، یا @username یا شناسه‌ی چت را بفرستید. (انصراف: /cancel)\nربات باید در آن ادمین باشد."
)
