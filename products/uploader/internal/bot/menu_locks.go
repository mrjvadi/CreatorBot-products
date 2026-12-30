package bot

import (
	"context"
	"errors"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/lang"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// S17 the lock library, S17a adding a channel, S18 one lock.
//
//	gl:l[:<page>]   list            gl:o:<id>   one lock       gl:add   add a channel (input)
//	gl:addl         add a link      gl:nt       leave notice   gl:tg:<id> on/off   gl:md:<id> mode
//	gl:cp:<id>      cap picker      gl:cs:<id>:<n>  set cap    gl:rs:<id>  restart the count
//	gl:i:<id>:<ti|url|cp>  typed    gl:rm:<id>  delete question (yes is the older gl:y<id>)

const glPerPage = 8

func init() {
	RegisterShortcut("gl", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.glListScreen(ctx, 0)
	}})
}

// lockLabel is the name of a lock in a line.
func lockLabel(l forcejoin.Lock) string {
	if l.Title != "" {
		return html.EscapeString(shorten(l.Title, 28))
	}
	if l.Kind == forcejoin.KindChat {
		return ui.Code(strconv.FormatInt(l.ChatID, 10))
	}
	return html.EscapeString(shorten(l.URL, 28))
}

func leaveNoticeOn(ctx context.Context, b *Bot) bool {
	v, _ := b.store.Setting(ctx, store.SettingLeaveNotice)
	return v != "0"
}

func (b *Bot) glListScreen(ctx context.Context, page int) ui.Screen {
	ls, ok := b.locks()
	if !ok {
		return noteScreen("⚠️", "قفل‌ها", msgGLUnavailable)
	}
	locks, err := ls.LockLibrary(ctx)
	if err != nil {
		b.log.Error("list locks", "err", err)
		return internalErr("gl:l")
	}
	if len(locks) == 0 {
		p := ui.NewPage("🔒", "قفل‌ها").Blank().Text("هنوز قفلی ندارید. با قفل، کاربر باید اول عضو کانالتان شود.")
		s := p.Screen()
		s.Add(ui.Primary("➕ افزودن کانال", "gl:add"), ui.Cb("➕ افزودن لینک", "gl:addl"))
		s.Add(ui.Nav("a:h")...)
		return s
	}
	pages := ui.Pages(len(locks), glPerPage)
	page = ui.Clamp(page, pages)
	from := page * glPerPage
	to := min(from+glPerPage, len(locks))
	chats := []int64{}
	for _, l := range locks[from:to] {
		if l.Kind == forcejoin.KindChat {
			chats = append(chats, l.ChatID)
		}
	}
	joins, _ := ls.LockJoins(ctx)
	p := ui.NewPage("🔒", "قفل‌ها").Blank().Text("قفل‌ها برای همهٔ کدها هستند. کاربر باید عضو باشد.")
	for i := from; i < to; i++ {
		l := locks[i]
		line := strconv.Itoa(i-from+1) + ". "
		if l.Kind == forcejoin.KindLink {
			line += "لینک: " + lockLabel(l)
		} else {
			line += lockLabel(l) + " · " + modeFa(l)
			if l.MemberCap > 0 {
				line += " · " + ui.Int(int64(joins[l.ID])) + " از " + ui.Int(int64(l.MemberCap)) + " عضو"
			} else {
				line += " · بدون سقف"
			}
		}
		switch {
		case l.Active:
			line += " 🟢"
		case l.OffReason == forcejoin.OffCap:
			line += " 🔴 سقف پر شد"
		default:
			line += " 🔴 خاموش"
		}
		p.Line(line)
	}
	if pages > 1 {
		p.Text(ui.PageOf(page, pages))
	}
	state := "روشن"
	if !leaveNoticeOn(ctx, b) {
		state = "خاموش"
	}
	p.Blank().Text("اعلان خروج: " + state)
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(to-from, func(i int) string { return ui.D("gl", "o", strconv.FormatInt(locks[from+i].ID, 10)) })...)
	s.Add(ui.Pager(page, pages, "gl:l:")...)
	s.Add(ui.Primary("➕ افزودن کانال", "gl:add"), ui.Cb("➕ افزودن لینک", "gl:addl"))
	s.Add(ui.Toggle("✉️", "اعلان خروج", state == "روشن", "gl:nt"))
	s.Add(ui.Nav("a:h")...)
	_ = chats
	return s
}

func (b *Bot) glLockScreen(ctx context.Context, ls lockStore, l forcejoin.Lock) ui.Screen {
	id := strconv.FormatInt(l.ID, 10)
	p := ui.NewPage("🔒", "قفل").Blank()
	p.Field("عنوان", lockLabel(l))
	status := "فعال"
	dot := ui.DotActive
	if !l.Active {
		status, dot = "خاموش", ui.DotStopped
		if l.OffReason == forcejoin.OffCap {
			status = "خاموش (سقف عضو پر شد)"
		}
	}
	mode := modeFa(l)
	p.Line(ui.Status(dot, status) + " · " + mode)
	if l.Kind == forcejoin.KindChat {
		p.Field("کانال", ui.Code(strconv.FormatInt(l.ChatID, 10)))
		joins, _ := ls.LockJoins(ctx)
		usage, _ := ls.UsageCounts(ctx, []int64{l.ChatID})
		members := ui.Int(int64(joins[l.ID])) + " عضو جدید"
		if l.MemberCap > 0 {
			members = ui.Int(int64(joins[l.ID])) + " از " + ui.Int(int64(l.MemberCap))
		}
		p.Line("عضوها: " + members + " · کدهای دارای این قفل: " + ui.Int(int64(usage[l.ChatID])))
		if l.URL == "" {
			p.Blank().Line(ui.Warn("لینک عضویت نیست؛ کاربر دکمهٔ عضویت نمی‌بیند."))
		}
	} else {
		p.Field("لینک", ui.Code(l.URL))
	}
	var requests ui.Btn
	if l.Kind == forcejoin.KindChat {
		requests = b.glRequestSwitch(ctx, p, l)
	}
	s := p.Screen()
	toggle := ui.Cb("⏸ خاموش‌کردن", ui.D("gl", "tg", id))
	if !l.Active {
		toggle = ui.Cb("▶️ روشن‌کردن", ui.D("gl", "tg", id))
	}
	if l.Kind == forcejoin.KindChat {
		modeBtn := ui.Cb("🔁 اختیاری شود", ui.D("gl", "md", id))
		if l.Mode == forcejoin.Optional {
			modeBtn = ui.Cb("🔁 اجباری شود", ui.D("gl", "md", id))
		}
		s.Add(toggle, modeBtn)
		s.Add(requests)
		s.Add(ui.Cb("🔢 سقف عضو", ui.D("gl", "cp", id)), ui.Cb("🔄 شروع شمارش از الان", ui.D("gl", "rs", id)))
	} else {
		s.Add(toggle)
	}
	s.Add(ui.Cb("✏️ عنوان", ui.D("gl", "i", id, "ti")), ui.Cb("✏️ لینک عضویت", ui.D("gl", "i", id, "url")))
	if b.reportsShown(ctx) {
		s.Add(ui.Cb(lang.Own.FA("bot.report.button"), ui.D("gl", "rp", id)))
	}
	s.Add(ui.Danger("🗑 حذف قفل", ui.D("gl", "rm", id)))
	s.Add(ui.Nav("gl:l")...)
	return s
}

func (b *Bot) glCapScreen(l forcejoin.Lock) ui.Screen {
	id := strconv.FormatInt(l.ID, 10)
	cur := "بدون سقف"
	if l.MemberCap > 0 {
		cur = ui.Int(int64(l.MemberCap)) + " عضو"
	}
	p := ui.NewPage("🔢", "سقف عضو").Blank().Field("قفل", lockLabel(l)).
		Text("سقف فعلی: " + cur).
		Text("وقتی تعداد عضوهای جدید به سقف برسد، قفل خودش خاموش می‌شود.")
	chip := func(label string, n int) ui.Btn {
		return ui.Chip(label, l.MemberCap == n, ui.D("gl", "cs", id, strconv.Itoa(n)))
	}
	s := p.Screen()
	s.Add(chip("بدون سقف", 0), chip("100", 100), chip("500", 500))
	s.Add(chip("1,000", 1000), ui.Cb("✏️ عدد دلخواه", ui.D("gl", "i", id, "cp")))
	s.Add(ui.Nav(ui.D("gl", "o", id))...)
	return s
}

func glMenu(ctx context.Context, b *Bot, c CallbackCtx, ls lockStore, parts []string) CallbackAnswer {
	verb := parts[0]
	arg := func(i int) string {
		if i+1 < len(parts) {
			return parts[i+1]
		}
		return ""
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	gone := func() CallbackAnswer {
		show(noteScreen("⚠️", "قفل پیدا نشد", "این قفل دیگر در کتابخانه نیست؛ شاید حذف شده.", []ui.Btn{ui.Cb("🔒 قفل‌ها", "gl:l")}))
		return CallbackAnswer{}
	}
	switch verb {
	case "l":
		page, _ := strconv.Atoi(arg(0))
		show(b.glListScreen(ctx, page))
		return CallbackAnswer{}
	case "add":
		b.AskInput(ctx, inLockAdd, c.Chat, c.User, c.MessageID, "gl:l", nil)
		return CallbackAnswer{}
	case "addl":
		b.AskInput(ctx, inLockLinkTitle, c.Chat, c.User, c.MessageID, "gl:l", nil)
		return CallbackAnswer{}
	case "nt":
		v := "0"
		if !leaveNoticeOn(ctx, b) {
			v = "1"
		}
		if err := b.store.SetSetting(ctx, store.SettingLeaveNotice, v); err != nil {
			b.log.Error("set leave notice", "err", err)
			return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
		}
		show(b.glListScreen(ctx, 0))
		return CallbackAnswer{Text: "🔔 اعلان خروج " + onOffFa(v == "1")}
	}

	id, err := strconv.ParseInt(arg(0), 10, 64)
	if err != nil || id <= 0 {
		return CallbackAnswer{}
	}
	l, err := ls.Lock(ctx, id)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return gone()
		}
		b.log.Error("read lock", "err", err)
		show(internalErr(ui.D("gl", "o", arg(0))))
		return CallbackAnswer{}
	}
	patch := func(p store.LockPatch, toast string) CallbackAnswer {
		out, err := ls.PatchLock(ctx, id, p)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return gone()
			}
			return CallbackAnswer{Text: plainText(b.glStoreError(err)), Alert: true}
		}
		show(b.glLockScreen(ctx, ls, out))
		return CallbackAnswer{Text: toast}
	}
	switch verb {
	case "o":
		show(b.glLockScreen(ctx, ls, l))
	case "tg":
		on := !l.Active
		toast := "▶️ قفل روشن شد"
		if !on {
			toast = "⏸ قفل خاموش شد"
		}
		return patch(store.LockPatch{Active: &on}, toast)
	case "md":
		if l.Kind != forcejoin.KindChat {
			return CallbackAnswer{Text: "قفلِ لینکی همیشه اختیاری است.", Alert: true}
		}
		m := forcejoin.Optional
		if l.Mode == forcejoin.Optional {
			m = forcejoin.Mandatory
		}
		return patch(store.LockPatch{Mode: &m}, "🔁 حالت قفل عوض شد")
	case "cp":
		if l.Kind != forcejoin.KindChat {
			show(noteScreen("⚠️", "سقف عضو", "برای قفلِ لینکی سقف نمی‌شود گذاشت؛ فقط کانال و گروه سقف دارند.", []ui.Btn{ui.Cb(ui.TextBack, ui.D("gl", "o", arg(0)))}))
			return CallbackAnswer{}
		}
		show(b.glCapScreen(l))
	case "cs":
		if l.Kind != forcejoin.KindChat {
			return CallbackAnswer{}
		}
		n, ok := parseCount(arg(1))
		if !ok {
			return CallbackAnswer{}
		}
		out, err := ls.PatchLock(ctx, id, store.LockPatch{MemberCap: &n})
		if err != nil {
			return CallbackAnswer{Text: plainText(b.glStoreError(err)), Alert: true}
		}
		show(b.glCapScreen(out))
		return CallbackAnswer{Text: "🔢 سقف ذخیره شد"}
	case "rp":
		show(b.glReportScreen(ctx, l))
	case "jr":
		return b.glToggleRequest(ctx, ls, c, l)
	case "rs":
		if l.Kind != forcejoin.KindChat {
			return CallbackAnswer{}
		}
		return patch(store.LockPatch{ResetProgress: true}, "🔄 شمارش از الان شروع شد")
	case "i":
		field := arg(1)
		if (field == "cp" && l.Kind != forcejoin.KindChat) || (field != "ti" && field != "url" && field != "cp") {
			return CallbackAnswer{}
		}
		b.AskInput(ctx, inLockEdit, c.Chat, c.User, c.MessageID, ui.D("gl", "o", arg(0)), map[string]string{"id": arg(0), "field": field})
	case "rm":
		show(glDeleteAsk(id, l))
	}
	return CallbackAnswer{}
}

// ── inputs ─────────────────────────────────────────────────────────────────

// inLockAdd is S17a (T07): a forwarded channel post, an @username, a chat id
// or a public t.me link.
var inLockAdd = RegisterInput("lock_add", InputSpec{
	Perm: admin.ManageSettings,
	Prompt: func(map[string]string) ui.Screen {
		p := ui.NewPage("➕", "افزودن کانال").Blank().
			Text("یکی را انجام دهید:").
			Text("• یک پست از کانال را به اینجا فوروارد کنید").
			Line("• یا نام کاربریِ کانال را بنویسید؛ مثلاً " + ui.Code("@mychannel")).
			Blank().Text("ربات باید در آن کانال ادمین باشد.")
		return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.InputCancel)})
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		ls, ok := b.locks()
		if !ok {
			s := noteScreen("⚠️", "قفل‌ها", msgGLUnavailable)
			return InputResult{Done: &s}
		}
		var (
			l   forcejoin.Lock
			msg string
		)
		opts := glAddOpts{mode: forcejoin.Mandatory}
		switch {
		case in.Msg.ForwardFromChat != nil:
			l, msg = b.glSave(ctx, ls, in.User, "", *in.Msg.ForwardFromChat, opts)
		case in.Text != "":
			ref, ok := forcejoin.ParseRef(strings.Fields(in.Text)[0])
			if !ok {
				return InputResult{Err: html.EscapeString(msgGLBadRef)}
			}
			l, msg = b.glSave(ctx, ls, in.User, ref, tg.Chat{}, opts)
		default:
			return InputResult{Err: "پستی از کانال را فوروارد کنید یا نام کاربریِ کانال را بنویسید."}
		}
		if msg != "" {
			if msg == msgTryLater || msg == msgGLUnavailable {
				return InputResult{Err: html.EscapeString(msg)}
			}
			return InputResult{Err: html.EscapeString(msg)}
		}
		s := b.glLockScreen(ctx, ls, l)
		return InputResult{Done: &s}
	},
})

// inLockLinkTitle and inLockLinkURL are the two steps of «➕ افزودن لینک».
var inLockLinkTitle = RegisterInput("lock_link_title", InputSpec{
	Perm: admin.ManageSettings,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("➕", "افزودن لینک", "عنوانِ دکمه را بنویسید؛ همان که کاربر می‌بیند.", "سایت ما", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		t := strings.TrimSpace(in.Text)
		if t == "" {
			return InputResult{Err: "عنوان نمی‌تواند خالی باشد."}
		}
		if n := len([]rune(t)); n > forcejoin.MaxTitle {
			return InputResult{Err: "عنوان تا " + ui.Int(int64(forcejoin.MaxTitle)) + " نویسه است."}
		}
		_ = b.tg.DeleteMessage(ctx, in.Chat, in.Msg.MessageID)
		b.AskInput(ctx, inLockLinkURL, in.Chat, in.User, in.MenuMsg, "gl:l", map[string]string{"title": t})
		return InputResult{Handled: true}
	},
})

const msgBadLockURL = "لینک باید با " + "<code>https://</code>" + " یا " + "<code>tg://</code>" + " شروع شود. مثلاً " + "<code>https://t.me/mychannel</code>" + "."

func validLockURL(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "tg://")
}

var inLockLinkURL = RegisterInput("lock_link_url", InputSpec{
	Perm: admin.ManageSettings,
	Prompt: func(d map[string]string) ui.Screen {
		return ui.PromptIcon("➕", "آدرس لینک", "آدرسی را بنویسید که دکمه باز می‌کند.", "https://t.me/mychannel", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		ls, ok := b.locks()
		if !ok {
			s := noteScreen("⚠️", "قفل‌ها", msgGLUnavailable)
			return InputResult{Done: &s}
		}
		u := strings.TrimSpace(in.Text)
		if !validLockURL(u) {
			return InputResult{Err: msgBadLockURL}
		}
		l, err := ls.UpsertLock(ctx, forcejoin.Lock{Kind: forcejoin.KindLink, Mode: forcejoin.Optional, URL: u, Title: in.Data["title"], CreatedBy: in.User})
		if err != nil {
			if errors.Is(err, store.ErrInvalid) {
				return InputResult{Err: b.glStoreError(err)}
			}
			b.log.Error("save link lock", "err", err)
			return InputResult{Err: html.EscapeString(msgTryLater)}
		}
		s := b.glLockScreen(ctx, ls, l)
		return InputResult{Done: &s}
	},
})

// inLockEdit changes one text of a lock (title, link) or its cap by typing.
var inLockEdit = RegisterInput("lock_edit", InputSpec{
	Perm: admin.ManageSettings,
	Prompt: func(d map[string]string) ui.Screen {
		switch d["field"] {
		case "url":
			return ui.PromptIcon("✏️", "لینک عضویت", "لینکی را بنویسید که دکمهٔ عضویت باز می‌کند.", "https://t.me/mychannel", ui.InputCancel)
		case "cp":
			return ui.PromptIcon("🔢", "سقف عضو", "سقفِ عضوهای جدید را بنویسید؛ 0 یعنی بدون سقف.", "500", ui.InputCancel)
		}
		return ui.PromptIcon("✏️", "عنوان قفل", "عنوانِ دکمه را بنویسید.", "کانال خبر", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		ls, ok := b.locks()
		if !ok {
			s := noteScreen("⚠️", "قفل‌ها", msgGLUnavailable)
			return InputResult{Done: &s}
		}
		id, _ := strconv.ParseInt(in.Data["id"], 10, 64)
		text := strings.TrimSpace(in.Text)
		var p store.LockPatch
		switch in.Data["field"] {
		case "url":
			if !validLockURL(text) {
				return InputResult{Err: msgBadLockURL}
			}
			p.URL = &text
		case "cp":
			n, ok := parseCount(text)
			if !ok {
				return InputResult{Err: msgNotANumber}
			}
			p.MemberCap = &n
		default:
			if text == "" {
				return InputResult{Err: "عنوان نمی‌تواند خالی باشد."}
			}
			p.Title = &text
		}
		l, err := ls.PatchLock(ctx, id, p)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				s := noteScreen("⚠️", "قفل پیدا نشد", "این قفل دیگر در کتابخانه نیست؛ شاید حذف شده.", []ui.Btn{ui.Cb("🔒 قفل‌ها", "gl:l")})
				return InputResult{Done: &s}
			}
			if errors.Is(err, store.ErrLockCapReached) || errors.Is(err, store.ErrInvalid) {
				return InputResult{Err: b.glStoreError(err)}
			}
			b.log.Error("edit lock", "err", err)
			return InputResult{Err: html.EscapeString(msgTryLater)}
		}
		s := b.glLockScreen(ctx, ls, l)
		return InputResult{Done: &s}
	},
})
