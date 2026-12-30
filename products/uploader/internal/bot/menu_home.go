package bot

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Package A (UX redesign): the shell. The admin home (S01), the admin help
// (S02), the hooks other packages plug into (no-argument slash shortcuts, the
// user home) and the "a:" callbacks. Spec: docs/bot-ux-spec.md section 3.1.

// ── hooks for the other packages ───────────────────────────────────────────

// UserScreen draws a user-side screen (the user home S30, the user help S30b).
// chat and user are the person's; editMsg is the message to edit in place (a
// pressed button's message) or 0 for a new one. It returns false when it did
// not draw anything, and the bot then falls back to its older behaviour.
type UserScreen func(ctx context.Context, b *Bot, chat, user, editMsg int64) bool

var (
	userHome UserScreen
	userHelp UserScreen
)

// RegisterUserHome sets the function package C uses to draw the user home. It
// runs for /start without an argument from a non-admin and for the «🏠 منوی
// اصلی» button pressed by a non-admin (callback "a:h"). Init-time, once.
func RegisterUserHome(h UserScreen) {
	if h == nil || userHome != nil {
		panic("bot: user home registered twice or nil")
	}
	userHome = h
}

// RegisterUserHelp sets the function that draws the user help (S30b) for
// /help from a non-admin and the callback "a:help" pressed by a non-admin.
// Init-time, once.
func RegisterUserHelp(h UserScreen) {
	if h == nil || userHelp != nil {
		panic("bot: user help registered twice or nil")
	}
	userHelp = h
}

// Shortcut makes a slash command open a screen when it is typed with no
// arguments (spec section 5: no usage text, ever). Commands with arguments
// still run as before. Any package registers its own from init().
type Shortcut struct {
	// Perm is what an admin needs; the command stays "unknown" to everyone
	// else, as before. Empty means any admin.
	Perm admin.Permission
	// Open builds the screen shown as a new message.
	Open func(ctx context.Context, b *Bot, c CmdContext) ui.Screen
}

var shortcuts = map[string]Shortcut{}

// RegisterShortcut adds the no-argument screen of /name. name is the same
// command name RegisterCommand uses (or a core command). Init-time only.
func RegisterShortcut(name string, s Shortcut) {
	if name == "" || name != strings.ToLower(name) || strings.ContainsAny(name, " /@") || s.Open == nil {
		panic(fmt.Sprintf("bot: bad shortcut %q", name))
	}
	if _, dup := shortcuts[name]; dup {
		panic(fmt.Sprintf("bot: shortcut %q is registered twice", name))
	}
	shortcuts[name] = s
}

// ShortcutNames lists the commands that have a no-argument screen.
func ShortcutNames() []string {
	out := make([]string, 0, len(shortcuts))
	for n := range shortcuts {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// openShortcut handles the commands the new UI answers with a screen: /start
// and /help with no argument, and every registered Shortcut. It reports
// whether it answered.
func (b *Bot) openShortcut(ctx context.Context, m *tg.Message, text string) bool {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return false
	}
	cmd := strings.ToLower(strings.TrimPrefix(fields[0], "/"))
	if i := strings.IndexByte(cmd, '@'); i >= 0 {
		cmd = cmd[:i]
	}
	if len(fields) > 1 {
		return false
	}
	chat, user := m.Chat.ID, m.From.ID
	a, err := b.store.Admin(ctx, user)
	isAdmin := err == nil
	ctx = withCmd(ctx, cmd)

	switch cmd {
	case "start":
		if !isAdmin {
			return userHome != nil && userHome(ctx, b, chat, user, 0)
		}
		b.syncAdminCommands(ctx, a)
		b.Render(ctx, chat, 0, b.homeScreen(ctx, a))
		return true
	case "help":
		if !isAdmin {
			return userHelp != nil && userHelp(ctx, b, chat, user, 0)
		}
		b.Render(ctx, chat, 0, adminHelp(a))
		return true
	}
	s, ok := shortcuts[cmd]
	if !ok || !isAdmin || (s.Perm != "" && !a.Can(s.Perm)) {
		return false
	}
	ctx = store.WithActor(ctx, user, "/"+cmd)
	b.Render(ctx, chat, 0, s.Open(ctx, b, CmdContext{Msg: m, Chat: chat, User: user, Admin: a, IsAdmin: true}))
	return true
}

// openHome is the home for whoever asks: S01 for an admin, the user home else.
func (b *Bot) openHome(ctx context.Context, chat, user int64) {
	if a, err := b.store.Admin(ctx, user); err == nil {
		b.Render(ctx, chat, 0, b.homeScreen(ctx, a))
		return
	}
	if userHome != nil {
		userHome(ctx, b, chat, user, 0)
	}
}

// ── S01 home ───────────────────────────────────────────────────────────────

func init() {
	RegisterCallback("a:", Callback{Run: aCallback})
	RegisterStaleHome(func(ctx context.Context, b *Bot, a admin.Admin) ui.Screen { return b.homeScreen(ctx, a) })
	RegisterShortcut("panel", Shortcut{Perm: admin.ViewStats, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen { return b.panelScreen() }})
}

// panelScreen is the web panel page: a link button when the address is known,
// and the way to the panel otherwise (never a bare error).
func (b *Bot) panelScreen() ui.Screen {
	p := ui.NewPage("🌐", "پنل وب").Blank()
	s := ui.Screen{}
	if b.panelURL == "" {
		p.Text(msgNoPanel)
		s.Text = p.String()
	} else {
		p.Text("با همین حساب تلگرام وارد شوید. این لینک ورود نیست، فقط پرش است.")
		s.Text = p.String()
		s.Add(ui.Link("🌐 باز کردن پنل", b.panelURL))
	}
	s.Add(ui.Nav("a:h")...)
	return s
}

// pairs packs buttons two to a row, the guide's maximum for labelled buttons.
func pairs(btns []ui.Btn) [][]ui.Btn {
	var rows [][]ui.Btn
	for i := 0; i < len(btns); i += 2 {
		rows = append(rows, btns[i:min(i+2, len(btns))])
	}
	return rows
}

// pendingUploadCount is the length of the users' upload queue (0 when the
// store has no such queue).
func (b *Bot) pendingUploadCount(ctx context.Context) int {
	us, ok := storeAs[interface {
		PendingUploads(ctx context.Context) (int, error)
	}](b)
	if !ok {
		return 0
	}
	n, err := us.PendingUploads(ctx)
	if err != nil {
		return 0
	}
	return n
}

// openReportCount is how many reports from users nobody has handled yet.
func (b *Bot) openReportCount(ctx context.Context) int {
	ds, ok := b.disc()
	if !ok {
		return 0
	}
	rs, err := ds.Reports(ctx, true, 200)
	if err != nil {
		return 0
	}
	return len(rs)
}

// homeScreen is S01. The counters are live; a section the admin may not use
// has no button and no number.
func (b *Bot) homeScreen(ctx context.Context, a admin.Admin) ui.Screen {
	p := ui.NewPage("🏠", "مدیریت ربات").Blank()
	if a.Can(admin.ManageCodes) || a.Can(admin.ViewStats) {
		c, _ := b.store.CodeStats(ctx)
		d, _ := b.store.DeliveryStats(ctx)
		p.Text(fmt.Sprintf("%s کد · %s فایل · امروز %s دریافت", ui.Int(int64(c.Total)), ui.Int(int64(c.Files)), ui.Int(int64(d.Today))))
	}
	var second []string
	if a.Can(admin.ManageUsers) || a.Can(admin.ViewStats) {
		u, _ := b.store.UserStats(ctx)
		second = append(second, ui.Int(int64(u.Total))+" کاربر")
	}
	reports, uploads := 0, 0
	if a.Can(admin.ManageCodes) {
		reports, uploads = b.openReportCount(ctx), b.pendingUploadCount(ctx)
		second = append(second, ui.Int(int64(reports))+" گزارش باز")
		if uploads > 0 {
			second = append(second, ui.Int(int64(uploads))+" آپلود در انتظار")
		}
	}
	if len(second) > 0 {
		p.Text(strings.Join(second, " · "))
	}
	p.Hint("یکی را انتخاب کنید. یا مستقیم فایل بفرستید تا کد بسازم.")

	s := ui.Screen{Text: p.String()}
	if a.Can(admin.ManageCodes) {
		s.Add(ui.Primary("➕ آپلود جدید", "n:go"))
		s.Add(ui.Cb("📥 وارد کردن از کانال", "im:new"))
		if uploads > 0 {
			s.Add(ui.Cb("📥 درخواست‌های آپلود ("+ui.Int(int64(uploads))+")", "uq:l"))
		}
	}
	var grid []ui.Btn
	add := func(ok bool, b ui.Btn) {
		if ok {
			grid = append(grid, b)
		}
	}
	codes, settings := a.Can(admin.ManageCodes), a.Can(admin.ManageSettings)
	add(codes, ui.Cb("🗂 کدها", "c:l:all:0"))
	add(codes, ui.Cb("📁 پوشه‌ها", "fd:l:-:0"))
	add(settings, ui.Cb("🔒 قفل‌ها", "gl:l"))
	add(a.Can(admin.Broadcast), ui.Cb("📣 پیام همگانی", "bc:h"))
	add(settings || a.Can(admin.ManageUsers), ui.Cb("💰 فروش و پلن‌ها", "pl:h"))
	add(a.Can(admin.ViewStats), ui.Cb("📊 آمار", "st:h"))
	add(a.Can(admin.ManageUsers), ui.Cb("👥 کاربران", "ad:u"))
	add(a.Can(admin.ManageAdmins), ui.Cb("🛡 ادمین‌ها", "ad:a"))
	add(settings, ui.Cb("⚙️ تنظیمات", "se:h"))
	add(settings, ui.Cb("💾 پشتیبان", "bk:h"))
	if b.panelURL != "" && a.Can(admin.ViewStats) {
		grid = append(grid, ui.Link("🌐 پنل وب", b.panelURL))
	}
	grid = append(grid, ui.Cb("❓ راهنما", "a:help"))
	s.AddRows(pairs(grid)...)
	return s
}

// ── S02 help ───────────────────────────────────────────────────────────────

// adminHelp is S02: one line per section the admin has.
func adminHelp(a admin.Admin) ui.Screen {
	p := ui.NewPage("❓", "راهنمای مدیر").Blank()
	line := func(ok bool, text string) {
		if ok {
			p.Text(text)
		}
	}
	line(a.Can(admin.ManageCodes), "➕ آپلود جدید: فایل‌ها را بفرستید و «پایان» را بزنید؛ لینک آماده است.")
	line(a.Can(admin.ManageCodes), "🗂 کدها: هر کد یک لینک است؛ قفل، رمز، سقف و انقضا از صفحهٔ خودش.")
	line(a.Can(admin.ManageCodes), "📁 پوشه‌ها: کدها را دسته‌بندی کنید؛ کاربر پوشه را مرور می‌کند.")
	line(a.Can(admin.ManageSettings), "🔒 قفل‌ها: کانال‌هایی که کاربر باید عضوشان باشد.")
	line(a.Can(admin.Broadcast), "📣 پیام همگانی: برای همهٔ کاربران، با پیش‌نمایش.")
	line(a.Can(admin.ManageSettings), "💰 فروش و پلن‌ها: فروشِ دسترسی به کدها.")
	line(a.Can(admin.ManageSettings), "⚙️ تنظیمات: متن‌ها، ارسال، امضا و کانال ذخیره.")
	line(a.Can(admin.ManageAdmins), "🛡 ادمین‌ها: افزودن ادمین و تعیین دسترسی هر کدام.")
	line(a.Can(admin.ManageSettings), "💾 پشتیبان: فایل پشتیبان بگیرید یا برگردانید.")
	line(a.Can(admin.ManageUsers), "👥 کاربران: مسدود کردن، پیام و صفر کردن دریافت‌ها.")
	p.Blank().Line(ui.Italic("هر کاری را با «لغو» یا " + ui.Code("/cancel") + " رها کنید."))
	return p.Screen(ui.Nav(""))
}

// aCallback serves the "a:" domain: h (home) and help.
func aCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	switch c.Arg {
	case "h":
		if c.IsAdmin {
			b.Render(ctx, c.Chat, c.MessageID, b.homeScreen(ctx, c.Admin))
		} else if userHome != nil {
			userHome(ctx, b, c.Chat, c.User, c.MessageID)
		}
	case "help":
		if c.IsAdmin {
			b.Render(ctx, c.Chat, c.MessageID, adminHelp(c.Admin))
		} else if userHelp != nil {
			userHelp(ctx, b, c.Chat, c.User, c.MessageID)
		}
	}
	return CallbackAnswer{}
}
