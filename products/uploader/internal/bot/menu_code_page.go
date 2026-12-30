package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/gate"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// S06 the code page, S07 the pickers, S08 more, S08b the delete question,
// S09 cover and caption, S10 the code's locks, S36 the plan. Every toggle and
// value button edits this one message (spec 3.3).

// typedDeleteOver is the number of deliveries above which deleting a code
// needs its name typed (owner decision 8).
var typedDeleteOver = 100

type codeOrderer interface {
	SetCodeOrder(ctx context.Context, ids []code.ID) error
}

// ── S06 the page ───────────────────────────────────────────────────────────

// capLabel is the value of the cap button.
func capLabel(g code.Gates) string {
	switch {
	case g.MaxTotalDeliveries > 0 && g.MaxDownloadsPerUser > 0:
		return "کل " + ui.Int(int64(g.MaxTotalDeliveries)) + " · هر نفر " + ui.Int(int64(g.MaxDownloadsPerUser))
	case g.MaxTotalDeliveries > 0:
		return ui.Int(int64(g.MaxTotalDeliveries)) + " دریافت"
	case g.MaxDownloadsPerUser > 0:
		return "هر نفر " + ui.Int(int64(g.MaxDownloadsPerUser)) + " بار"
	}
	return "ندارد"
}

func (b *Bot) expiryLabel(g code.Gates) string {
	switch {
	case g.ExpiresAt.IsZero():
		return "ندارد"
	case !g.ExpiresAt.After(b.now()):
		return "تمام شد"
	}
	return b.rel(g.ExpiresAt)
}

// planLabel is the paywall of a code in words.
func (b *Bot) planLabel(ctx context.Context, ent string) string {
	switch {
	case ent == "":
		return "ندارد"
	case ent == "any":
		return "هر پلن"
	case strings.HasPrefix(ent, "plan:"):
		if ps, ok := b.pays(); ok {
			if id, err := strconv.ParseInt(strings.TrimPrefix(ent, "plan:"), 10, 64); err == nil {
				if p, err := ps.Plan(ctx, id); err == nil {
					return shorten(p.Title, 14)
				}
			}
		}
		return "یک پلن"
	}
	return "ندارد"
}

// captionAboveState reports whether every item that can carry a caption above
// has it, and how many items can.
func captionAboveState(c code.Code) (on bool, able int) {
	on = true
	for _, it := range c.Items {
		if !code.SupportsCaptionAbove(it.Kind) {
			continue
		}
		able++
		if !it.CaptionAbove {
			on = false
		}
	}
	return on && able > 0, able
}

// codePageScreen is S06.
func (b *Bot) codePageScreen(ctx context.Context, c code.Code, adm admin.Admin) ui.Screen {
	id := string(c.ID)
	p := ui.NewPage("🗂", "صفحهٔ کد").Blank()
	p.Field("کد", ui.Code(string(c.Slug)))
	p.Line(stateLine(c, b.now()) + " · " + countFa(len(c.Items), "فایل") + " · ساخته‌شده " + ui.Jalali(c.CreatedAt))
	p.FieldText("عنوان", titleOrNone(c))
	if nums, ok := storeAs[codeNumbers](b); ok {
		if d, err := nums.DeliveriesForCode(ctx, c.ID, 7); err == nil {
			p.Line("دریافت: " + countFa(d.Total, "بار") + " (7 روز اخیر: " + ui.Int(int64(d.Last7d)) + ")")
		}
	}
	link := b.deepLink(c.Slug)
	if b.ownLinkIsClosed(ctx, c.ID) {
		link = ""
		p.Blank().Line(ui.Warn(msgOwnLinkClosed))
	}
	if link != "" {
		p.Blank().Line("لینک:").Line(ui.Code(link))
	}
	switch {
	case c.IsEmpty():
		p.Blank().Line(ui.Warn("این کد فایل ندارد."))
	case c.DeliverableWith(b.fingerprint) != nil:
		p.Blank().Line(ui.Warn("بعضی فایل‌ها با توکن دیگری آپلود شده‌اند؛ دوباره آپلودشان کنید."))
	default:
		p.Hint("برای تغییر هر مورد، دکمه‌اش را بزنید.")
	}

	s := ui.Screen{Text: p.String()}
	switch {
	case link != "":
		s.Add(ui.CopyBtn("📋 کپی لینک", link).Styled(ui.StylePrimary), ui.Link("📤 اشتراک‌گذاری", shareURL(link)))
	default:
		s.Add(ui.CopyBtn("📋 کپی کد", string(c.Slug)).Styled(ui.StylePrimary))
	}
	files := ui.Cb("📎 فایل‌ها ("+ui.Int(int64(len(c.Items)))+")", ui.D("c", "f", id, "0"))
	if c.IsEmpty() {
		files = ui.Cb("➕ افزودن فایل", ui.D("c", "ad", id))
	}
	row2 := []ui.Btn{files}
	if adm.Can(admin.ViewStats) {
		row2 = append(row2, ui.Cb("📊 آمار کد", ui.D("c", "st", id)))
	}
	s.Add(row2...)
	s.Add(codeLinkButton(c.ID))
	s.Add(ui.Toggle("🛡", "محافظت", c.ProtectContent, ui.D("c", "t", id, "pr")),
		ui.Value("⏱", "حذف خودکار", ui.Seconds(int(c.Gates.AutoDeleteAfter/time.Second)), ui.D("c", "p", id, "ad")))
	pw := "ندارد"
	if c.Gates.HasPassword() {
		pw = "دارد"
	}
	s.Add(ui.Value("🔢", "سقف", capLabel(c.Gates), ui.D("c", "p", id, "cp")),
		ui.Value("🔑", "رمز", pw, ui.D("c", "i", id, "pw")))
	locks := "ندارد"
	if n := len(c.Gates.RequireMembership); n > 0 {
		locks = ui.Int(int64(n)) + " کانال"
	}
	s.Add(ui.Value("📅", "انقضا", b.expiryLabel(c.Gates), ui.D("c", "p", id, "ex")),
		ui.Value("🔒", "قفل", locks, ui.D("c", "p", id, "lk")))
	s.Add(ui.Cb("🖼 کاور و کپشن", ui.D("c", "p", id, "cv")),
		ui.Value("💳", "پلن", b.planLabel(ctx, c.Gates.Entitlement), ui.D("pl", "cd", id)))
	if c.Enabled {
		s.Add(ui.Cb("⏸ توقف کد", ui.D("c", "t", id, "en")), ui.Cb("⚙️ بیشتر", ui.D("c", "m", id)))
	} else {
		s.Add(ui.Cb("▶️ ادامهٔ کد", ui.D("c", "t", id, "en")), ui.Cb("⚙️ بیشتر", ui.D("c", "m", id)))
	}
	s.Add(ui.Nav("c:l:all:0")...)
	return s
}

// ── the router of everything that starts from a code ───────────────────────

func (b *Bot) codePageRoute(ctx context.Context, c CallbackCtx, verb string, args []string) CallbackAnswer {
	if len(args) == 0 {
		return CallbackAnswer{}
	}
	id := args[0]
	cd, ok := b.loadCodeByID(ctx, id)
	if !ok {
		b.Render(ctx, c.Chat, c.MessageID, codeGone())
		return CallbackAnswer{}
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	field := arg(1)
	switch verb {
	case "o":
		show(b.codePageScreen(ctx, cd, c.Admin))
	case "t":
		return b.cmenuToggle(ctx, c, cd, field)
	case "p":
		show(b.cmenuPicker(ctx, c, cd, field, arg(2)))
	case "s":
		return b.cmenuSet(ctx, c, cd, field, args[2:])
	case "i":
		return b.cmenuAsk(ctx, c, cd, field, arg(2))
	case "m":
		show(b.codeMoreScreen(cd))
	case "x":
		return b.cmenuAskDelete(ctx, c.Chat, c.MessageID, c.User, cd)
	case "xy":
		return b.cmenuDelete(ctx, c.Chat, c.MessageID, c.User, cd)
	case "st":
		return b.cmenuStats(ctx, c, cd)
	}
	return CallbackAnswer{}
}

// ── toggles ────────────────────────────────────────────────────────────────

func onOffFa(v bool) string {
	if v {
		return "روشن شد"
	}
	return "خاموش شد"
}

func (b *Bot) cmenuToggle(ctx context.Context, c CallbackCtx, cd code.Code, field string) CallbackAnswer {
	toast := ""
	switch field {
	case "pr":
		cd.ProtectContent = !cd.ProtectContent
		toast = "🛡 محافظت " + onOffFa(cd.ProtectContent)
	case "en":
		cd.Enabled = !cd.Enabled
		toast = "▶️ کد دوباره فعال شد"
		if !cd.Enabled {
			toast = "⏸ کد متوقف شد"
		}
	case "ca":
		on, able := captionAboveState(cd)
		if able == 0 {
			return CallbackAnswer{Text: "کپشن بالا فقط برای عکس، ویدیو و گیف است؛ این کد چنین فایلی ندارد.", Alert: true}
		}
		for i := range cd.Items {
			if code.SupportsCaptionAbove(cd.Items[i].Kind) {
				cd.Items[i].CaptionAbove = !on
			}
		}
		toast = "🖼 کپشن بالا " + onOffFa(!on)
	default:
		return CallbackAnswer{}
	}
	if msg := b.save(ctx, cd, ""); msg != "" {
		return CallbackAnswer{Text: plainText(msg), Alert: true}
	}
	if field == "ca" {
		b.Render(ctx, c.Chat, c.MessageID, b.coverScreen(cd))
	} else {
		b.Render(ctx, c.Chat, c.MessageID, b.codePageScreen(ctx, cd, c.Admin))
	}
	return CallbackAnswer{Text: toast}
}

// ── S07 pickers ────────────────────────────────────────────────────────────

func (b *Bot) cmenuPicker(ctx context.Context, c CallbackCtx, cd code.Code, field, extra string) ui.Screen {
	switch field {
	case "ad":
		return autoDeleteScreen(cd)
	case "cp":
		return capScreen(cd)
	case "ex":
		return b.expiryScreen(cd)
	case "lk":
		return b.codeLocksScreen(ctx, cd)
	case "lka":
		return b.codeAddLockScreen(ctx, cd, c.Admin.Can(admin.ManageSettings))
	case "lkr":
		return b.codeRemoveLockScreen(ctx, cd)
	case "cv":
		return b.coverScreen(cd)
	case "pl":
		return b.planScreen(ctx, cd)
	case "fo":
		page, _ := strconv.Atoi(extra)
		return b.moveToFolderScreen(ctx, cd, page)
	case "od":
		return b.orderScreen(ctx, cd)
	}
	return b.codePageScreen(ctx, cd, c.Admin)
}

var autoDeletePresets = []int{0, 10, 30, 60, 300, 1800, code.MaxAutoDeleteSeconds}

func autoDeleteCallbackSeconds(value string) (int, bool) {
	if seconds, marked := strings.CutSuffix(value, "s"); marked {
		n, ok := parseCount(seconds)
		return n, ok && n <= code.MaxAutoDeleteSeconds
	}
	n, ok := parseCount(value)
	if !ok || n > code.MaxAutoDeleteSeconds/60 {
		return 0, false
	}
	return n * 60, true
}

func autoDeleteScreen(cd code.Code) ui.Screen {
	id := string(cd.ID)
	cur := int(cd.Gates.AutoDeleteAfter / time.Second)
	p := ui.NewPage("⏱", "حذف خودکار").Blank().
		Text("بعد از دریافت، فایل‌ها از چتِ کاربر پاک می‌شوند. الان: " + ui.Seconds(cur) + ".").
		Hint("کاربر قبل از پاک‌شدن هشدار می‌گیرد.")
	chip := func(m int) ui.Btn {
		return ui.Chip(ui.Seconds(m), cur == m, ui.D("c", "s", id, "ad", strconv.Itoa(m)+"s"))
	}
	s := p.Screen()
	var chips []ui.Btn
	for _, seconds := range autoDeletePresets {
		chips = append(chips, chip(seconds))
	}
	s.AddRows(ui.ChipRows(3, chips...)...)
	s.Add(ui.Cb("✏️ مقدار دلخواه", ui.D("c", "i", id, "ad")))
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

func capScreen(cd code.Code) ui.Screen {
	id := string(cd.ID)
	g := cd.Gates
	total, per := "نامحدود", "نامحدود"
	if g.MaxTotalDeliveries > 0 {
		total = ui.Int(int64(g.MaxTotalDeliveries)) + " دریافت"
	}
	if g.MaxDownloadsPerUser > 0 {
		per = ui.Int(int64(g.MaxDownloadsPerUser)) + " بار"
	}
	p := ui.NewPage("🔢", "سقف دریافت").Blank().
		Text("کل: " + total + " · هر کاربر: " + per).
		Text("بعد از رسیدن به سقفِ کل، کد برای همه بسته می‌شود.")
	tot := func(n int, label string) ui.Btn {
		return ui.Chip(label, g.MaxTotalDeliveries == n, ui.D("c", "s", id, "cp", strconv.Itoa(n)))
	}
	s := p.Screen()
	s.Add(tot(0, "کل: نامحدود"), tot(10, "کل: 10"), tot(100, "کل: 100"))
	s.Add(tot(500, "کل: 500"), ui.Cb("✏️ کلِ دلخواه", ui.D("c", "i", id, "cp")))
	s.Add(ui.Chip("هر کاربر: 1 بار", g.MaxDownloadsPerUser == 1, ui.D("c", "s", id, "lm", "1")),
		ui.Chip("هر کاربر: نامحدود", g.MaxDownloadsPerUser == 0, ui.D("c", "s", id, "lm", "0")))
	s.Add(ui.Cb("✏️ هر کاربرِ دلخواه", ui.D("c", "i", id, "lm")))
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

func (b *Bot) expiryScreen(cd code.Code) ui.Screen {
	id := string(cd.ID)
	p := ui.NewPage("📅", "انقضا").Blank()
	if cd.Gates.ExpiresAt.IsZero() {
		p.Text("این کد انقضا ندارد.")
	} else if !cd.Gates.ExpiresAt.After(b.now()) {
		p.Text("مهلت این کد تمام شده است.")
	} else {
		p.Text("تا " + b.rel(cd.Gates.ExpiresAt) + " (" + ui.JalaliTime(cd.Gates.ExpiresAt) + ") فعال است.")
	}
	chip := func(label string, h int) ui.Btn {
		return ui.Chip(label, h == 0 && cd.Gates.ExpiresAt.IsZero(), ui.D("c", "s", id, "ex", strconv.Itoa(h)))
	}
	s := p.Screen()
	s.Add(chip("1 ساعت", 1), chip("1 روز", 24), chip("7 روز", 168))
	s.Add(chip("30 روز", 720), chip("بدون انقضا", 0))
	s.Add(ui.Cb("✏️ تعدادِ ساعتِ دلخواه", ui.D("c", "i", id, "ex")))
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

// ── S09 cover and caption ──────────────────────────────────────────────────

func (b *Bot) coverScreen(cd code.Code) ui.Screen {
	id := string(cd.ID)
	on, able := captionAboveState(cd)
	videos, covers := 0, 0
	for _, it := range cd.Items {
		if it.Kind == code.KindVideo {
			videos++
			if it.Cover.IsSet() {
				covers++
			}
		}
	}
	p := ui.NewPage("🖼", "کاور و کپشن").Blank()
	if able == 0 {
		p.Text("کپشن بالای رسانه: ندارد (این کد عکس، ویدیو یا گیف ندارد)")
	} else {
		p.Text("کپشن بالای رسانه: " + yesNo(on) + " (فقط عکس، ویدیو و گیف)")
	}
	switch {
	case videos == 0:
		p.Text("کاور: ندارد (فقط برای ویدیو)")
	case covers == 0:
		p.Text("کاور: ندارد")
	default:
		p.Text("کاور: " + ui.Int(int64(covers)) + " از " + ui.Int(int64(videos)) + " ویدیو")
	}
	s := p.Screen()
	s.Add(ui.Toggle("🖼", "کپشن بالا", on, ui.D("c", "t", id, "ca")), ui.Cb("🖼 تنظیم کاور", ui.D("c", "i", id, "cv")))
	if covers > 0 {
		s.Add(ui.Cb("🗑 برداشتن کاور", ui.D("c", "s", id, "cv", "off")))
	}
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

// ── S10 the code's locks ───────────────────────────────────────────────────

// lockInfo names a chat lock of a code and says whether a join button exists.
func (b *Bot) lockInfo(ctx context.Context, chat int64) (title string, hasLink bool) {
	if ls, ok := b.locks(); ok {
		if l, err := ls.LockForChat(ctx, chat); err == nil {
			return lockName(l), l.URL != ""
		}
	}
	t, u := b.lockDisplay(ctx, chat)
	return t, u != ""
}

func (b *Bot) codeLocksScreen(ctx context.Context, cd code.Code) ui.Screen {
	id := string(cd.ID)
	p := ui.NewPage("🔒", "قفل‌های کد").Blank()
	p.Field("کد", ui.Code(string(cd.Slug)))
	chats := cd.Gates.RequireMembership
	if len(chats) == 0 {
		p.Blank().Text("این کد قفلی ندارد؛ هر کس کد را بفرستد فایل را می‌گیرد.")
	} else {
		p.Blank().Text("کاربر باید عضو این‌ها باشد:")
		for i, chat := range chats {
			title, link := b.lockInfo(ctx, chat)
			line := strconv.Itoa(i+1) + ". " + html.EscapeString(shorten(title, 28))
			if !link {
				line += " ⚠️"
			}
			p.Line(line)
		}
		for _, chat := range chats {
			if _, link := b.lockInfo(ctx, chat); !link {
				p.Blank().Line(ui.Warn("برای بعضی قفل‌ها لینک عضویت نیست؛ کاربر دکمهٔ عضویت نمی‌بیند."))
				break
			}
		}
	}
	p.Hint("قفل‌های همهٔ کدها از «🔒 قفل‌ها» در خانه مدیریت می‌شوند.")
	s := p.Screen()
	row := []ui.Btn{ui.Cb("➕ افزودن قفل", ui.D("c", "p", id, "lka"))}
	if len(chats) > 0 {
		row = append(row, ui.Cb("🗑 برداشتن قفل", ui.D("c", "p", id, "lkr")))
	}
	s.Add(row...)
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

func (b *Bot) codeAddLockScreen(ctx context.Context, cd code.Code, canAdd bool) ui.Screen {
	id := string(cd.ID)
	back := ui.D("c", "p", id, "lk")
	ls, ok := b.locks()
	if !ok {
		return unavailableScreen()
	}
	all, err := ls.LockLibrary(ctx)
	if err != nil {
		b.log.Error("list locks", "err", err)
		return internalErr(ui.D("c", "p", id, "lka"))
	}
	have := map[int64]bool{}
	for _, chat := range cd.Gates.RequireMembership {
		have[chat] = true
	}
	var free []int64
	p := ui.NewPage("🔒", "افزودن قفل").Blank()
	var chips []ui.Btn
	n := 0
	for _, l := range all {
		if l.Kind != "chat" || have[l.ChatID] {
			continue
		}
		n++
		if n > 9 {
			break
		}
		free = append(free, l.ID)
		p.Line(strconv.Itoa(n) + ". " + html.EscapeString(shorten(lockName(l), 28)))
		chips = append(chips, ui.Cb(strconv.Itoa(n), ui.D("c", "s", id, "lka", strconv.FormatInt(l.ID, 10))))
	}
	if n == 0 {
		p.Text("قفلی در کتابخانه نیست که به این کد اضافه نشده باشد.")
	} else {
		p.Hint("شمارهٔ کانال را بزنید.")
	}
	s := p.Screen()
	s.AddRows(ui.ChipRows(3, chips...)...)
	if canAdd { // the library belongs to manage_settings
		s.Add(ui.Cb("➕ قفل جدید", "gl:add"))
	}
	s.Add(ui.Nav(back)...)
	_ = free
	return s
}

func (b *Bot) codeRemoveLockScreen(ctx context.Context, cd code.Code) ui.Screen {
	id := string(cd.ID)
	p := ui.NewPage("🔒", "برداشتن قفل").Blank()
	var chips []ui.Btn
	for i, chat := range cd.Gates.RequireMembership {
		title, _ := b.lockInfo(ctx, chat)
		p.Line(strconv.Itoa(i+1) + ". " + html.EscapeString(shorten(title, 28)))
		chips = append(chips, ui.Cb(strconv.Itoa(i+1), ui.D("c", "s", id, "lkr", strconv.FormatInt(chat, 10))))
	}
	p.Hint("کدام قفل برداشته شود؟")
	s := p.Screen()
	s.AddRows(ui.ChipRows(3, chips...)...)
	s.Add(ui.Nav(ui.D("c", "p", id, "lk"))...)
	return s
}

// ── S36 the plan ───────────────────────────────────────────────────────────

// planScreen is the plan of one code: package C's page (pl:cd), so the code
// page's button and an older message's c:p:<id>:pl show the same thing.
func (b *Bot) planScreen(ctx context.Context, cd code.Code) ui.Screen {
	ps, ok := b.pays()
	if !ok {
		return unavailableScreen()
	}
	return b.plCodePlan(ctx, ps, string(cd.ID))
}

// ── move to a folder, order ────────────────────────────────────────────────

func (b *Bot) moveToFolderScreen(ctx context.Context, cd code.Code, page int) ui.Screen {
	id := string(cd.ID)
	return b.folderPickScreen(ctx, folderPick{
		Icon: "📁", Title: "انتقال به پوشه", Line: "کد به کدام پوشه برود؟",
		Page: page, PagerPrefix: "c:p:" + id + ":fo:",
		Choose:   func(fid string) string { return ui.D("c", "s", id, "fo", fid) },
		RootText: "📁 بدون پوشه", RootData: ui.D("c", "s", id, "fo", "-"),
		Back: ui.D("c", "m", id),
	})
}

func (b *Bot) orderScreen(ctx context.Context, cd code.Code) ui.Screen {
	id := string(cd.ID)
	fs, ok := b.folderAdmin()
	if !ok {
		return unavailableScreen()
	}
	list, err := fs.FolderCodes(ctx, cd.Folder)
	if err != nil {
		b.log.Error("folder codes", "err", err)
		return internalErr(ui.D("c", "p", id, "od"))
	}
	pos := 0
	for i, fc := range list {
		if fc.ID == cd.ID {
			pos = i + 1
		}
	}
	where := "بدون پوشه"
	if cd.Folder != "" {
		where = "پوشهٔ «" + html.EscapeString(b.folderTitle(ctx, cd.Folder)) + "»"
	}
	p := ui.NewPage("🔢", "ترتیب در فهرست").Blank().
		Line("جایگاه: " + ui.Int(int64(pos)) + " از " + ui.Int(int64(len(list))) + " در " + where).
		Hint("فهرستِ پوشه و مرورِ کاربران به همین ترتیب است.")
	s := p.Screen()
	s.Add(ui.Cb("⬆️ اول فهرست", ui.D("c", "s", id, "od", "first")), ui.Cb("⬆️ یکی بالاتر", ui.D("c", "s", id, "od", "up")))
	s.Add(ui.Cb("⬇️ یکی پایین‌تر", ui.D("c", "s", id, "od", "down")), ui.Cb("⬇️ آخر فهرست", ui.D("c", "s", id, "od", "last")))
	s.Add(ui.Nav(ui.D("c", "m", id))...)
	return s
}

// ── S08 more ───────────────────────────────────────────────────────────────

func (b *Bot) codeMoreScreen(cd code.Code) ui.Screen {
	id := string(cd.ID)
	p := ui.NewPage("⚙️", "بیشتر").Blank().Field("کد", ui.Code(string(cd.Slug))).Text("نام کد، ترتیب در فهرست، پوشه و حذف.")
	s := p.Screen()
	s.Add(ui.Cb("✏️ نام کد", ui.D("c", "i", id, "nm")), ui.Cb("✏️ عنوان", ui.D("c", "i", id, "ti")))
	s.Add(ui.Cb("📁 انتقال به پوشه", ui.D("c", "p", id, "fo", "0")), ui.Cb("🔢 ترتیب در فهرست", ui.D("c", "p", id, "od")))
	s.Add(ui.Danger("🗑 حذف کد", ui.D("c", "x", id)))
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

// ── setters ────────────────────────────────────────────────────────────────

func (b *Bot) cmenuSet(ctx context.Context, c CallbackCtx, cd code.Code, field string, vals []string) CallbackAnswer {
	val := ""
	if len(vals) > 0 {
		val = vals[0]
	}
	back := func(s ui.Screen, toast string) CallbackAnswer {
		b.Render(ctx, c.Chat, c.MessageID, s)
		return CallbackAnswer{Text: toast}
	}
	fail := func(msg string) CallbackAnswer { return CallbackAnswer{Text: msg, Alert: true} }
	saved := func() string { return b.save(ctx, cd, "") }

	switch field {
	case "ad":
		m, ok := autoDeleteCallbackSeconds(val)
		if !ok {
			return CallbackAnswer{}
		}
		cd.Gates.AutoDeleteAfter = time.Duration(m) * time.Second
		if err := cd.Gates.Validate(); err != nil {
			return fail("حداکثر 48 ساعت ممکن است.")
		}
		if msg := saved(); msg != "" {
			return fail(plainText(msg))
		}
		return back(autoDeleteScreen(cd), "⏱ حذف خودکار: "+ui.Seconds(m))
	case "cp", "lm":
		n, ok := parseCount(val)
		if !ok {
			return CallbackAnswer{}
		}
		if field == "cp" {
			cd.Gates.MaxTotalDeliveries = n
		} else {
			cd.Gates.MaxDownloadsPerUser = n
		}
		if msg := saved(); msg != "" {
			return fail(plainText(msg))
		}
		return back(capScreen(cd), "🔢 سقف ذخیره شد")
	case "ex":
		h, ok := parseCount(val)
		if !ok {
			return CallbackAnswer{}
		}
		if h == 0 {
			cd.Gates.ExpiresAt = time.Time{}
		} else {
			cd.Gates.ExpiresAt = b.now().Add(time.Duration(h) * time.Hour)
		}
		if msg := saved(); msg != "" {
			return fail(plainText(msg))
		}
		return back(b.expiryScreen(cd), "📅 انقضا ذخیره شد")
	case "lka":
		return b.cmenuAddLock(ctx, c, cd, val)
	case "lkr":
		chat, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return CallbackAnswer{}
		}
		kept := cd.Gates.RequireMembership[:0:0]
		for _, have := range cd.Gates.RequireMembership {
			if have != chat {
				kept = append(kept, have)
			}
		}
		cd.Gates.RequireMembership = kept
		if msg := saved(); msg != "" {
			return fail(plainText(msg))
		}
		return back(b.codeLocksScreen(ctx, cd), "🔒 قفل برداشته شد")
	case "cv":
		if val != "off" {
			return CallbackAnswer{}
		}
		n := 0
		for i := range cd.Items {
			if cd.Items[i].Cover.IsSet() {
				cd.Items[i].Cover = code.Cover{}
				n++
			}
		}
		if n == 0 {
			return back(b.coverScreen(cd), "")
		}
		if msg := saved(); msg != "" {
			return fail(plainText(msg))
		}
		return back(b.coverScreen(cd), "🖼 کاور برداشته شد")
	case "pw":
		if val != "off" {
			return CallbackAnswer{}
		}
		cd.Gates.PasswordHash = nil
		if msg := saved(); msg != "" {
			return fail(plainText(msg))
		}
		return back(b.codePageScreen(ctx, cd, c.Admin), "🔑 رمز برداشته شد")
	case "pl":
		return b.cmenuSetPlan(ctx, c, cd, val)
	case "fcx":
		return b.clearFileCaption(ctx, c, cd, val)
	case "fo":
		fs, ok := b.folderAdmin()
		if !ok {
			return fail(msgFolderUnavailable)
		}
		dest := val
		if dest == "-" {
			dest = ""
		}
		if _, err := fs.MoveCodes(ctx, []code.ID{cd.ID}, dest); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return fail("این پوشه دیگر وجود ندارد.")
			}
			b.log.Error("move code", "err", err)
			return fail(plainText(msgTryLater))
		}
		cd.Folder = dest
		toast := "📁 کد از پوشه بیرون آمد"
		if dest != "" {
			toast = "📁 کد منتقل شد"
		}
		return back(b.codeMoreScreen(cd), toast)
	case "od":
		return b.cmenuSetOrder(ctx, c, cd, val)
	}
	return CallbackAnswer{}
}

func (b *Bot) cmenuAddLock(ctx context.Context, c CallbackCtx, cd code.Code, val string) CallbackAnswer {
	ls, ok := b.locks()
	if !ok {
		return CallbackAnswer{Text: msgGLUnavailable, Alert: true}
	}
	lid, err := strconv.ParseInt(val, 10, 64)
	if err != nil {
		return CallbackAnswer{}
	}
	l, err := ls.Lock(ctx, lid)
	if err != nil || l.Kind != "chat" {
		return CallbackAnswer{Text: "این قفل دیگر در کتابخانه نیست.", Alert: true}
	}
	for _, have := range cd.Gates.RequireMembership {
		if have == l.ChatID {
			return CallbackAnswer{Text: "این قفل از قبل روی کد هست."}
		}
	}
	cd.Gates.RequireMembership = append(append([]int64(nil), cd.Gates.RequireMembership...), l.ChatID)
	if msg := b.save(ctx, cd, ""); msg != "" {
		return CallbackAnswer{Text: plainText(msg), Alert: true}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.codeLocksScreen(ctx, cd))
	return CallbackAnswer{Text: "🔒 قفل اضافه شد"}
}

func (b *Bot) cmenuSetPlan(ctx context.Context, c CallbackCtx, cd code.Code, val string) CallbackAnswer {
	ps, ok := b.pays()
	if !ok {
		return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
	}
	ent := ""
	switch val {
	case "off":
	case "any":
		ent = "any"
	default:
		pid, err := strconv.ParseInt(val, 10, 64)
		if err != nil {
			return CallbackAnswer{}
		}
		if _, err := ps.Plan(ctx, pid); err != nil {
			return CallbackAnswer{Text: "این پلن دیگر وجود ندارد.", Alert: true}
		}
		ent = "plan:" + val
	}
	if err := ps.SetEntitlement(ctx, string(cd.ID), ent); err != nil {
		b.log.Error("set entitlement", "err", err)
		return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
	}
	cd.Gates.Entitlement = ent
	b.Render(ctx, c.Chat, c.MessageID, b.codePageScreen(ctx, cd, c.Admin))
	toast := "💳 پلن ذخیره شد"
	if ent == "" {
		toast = "💳 کد رایگان شد"
	}
	return CallbackAnswer{Text: toast}
}

func (b *Bot) cmenuSetOrder(ctx context.Context, c CallbackCtx, cd code.Code, how string) CallbackAnswer {
	fs, ok := b.folderAdmin()
	ord, ok2 := storeAs[codeOrderer](b)
	if !ok || !ok2 {
		return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
	}
	list, err := fs.FolderCodes(ctx, cd.Folder)
	if err != nil {
		return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
	}
	ids := make([]code.ID, 0, len(list))
	at := -1
	for _, fc := range list {
		if fc.ID == cd.ID {
			at = len(ids)
		}
		ids = append(ids, fc.ID)
	}
	if at < 0 {
		return CallbackAnswer{}
	}
	to := at
	switch how {
	case "first":
		to = 0
	case "up":
		to = max(0, at-1)
	case "down":
		to = min(len(ids)-1, at+1)
	case "last":
		to = len(ids) - 1
	default:
		return CallbackAnswer{}
	}
	if to != at {
		ids = append(ids[:at], ids[at+1:]...)
		ids = append(ids[:to], append([]code.ID{cd.ID}, ids[to:]...)...)
		if err := ord.SetCodeOrder(ctx, ids); err != nil {
			b.log.Error("order codes", "err", err)
			return CallbackAnswer{Text: plainText(msgTryLater), Alert: true}
		}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.orderScreen(ctx, cd))
	return CallbackAnswer{Text: "🔢 ترتیب ذخیره شد"}
}

// ── stats ──────────────────────────────────────────────────────────────────

func (b *Bot) cmenuStats(ctx context.Context, c CallbackCtx, cd code.Code) CallbackAnswer {
	if !c.Admin.Can(admin.ViewStats) {
		return CallbackAnswer{}
	}
	nums, ok := storeAs[codeNumbers](b)
	if !ok {
		return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
	}
	d, err := nums.DeliveriesForCode(ctx, cd.ID, 7)
	if err != nil {
		b.log.Error("code deliveries", "err", err)
		b.Render(ctx, c.Chat, c.MessageID, internalErr(ui.D("c", "st", string(cd.ID))))
		return CallbackAnswer{}
	}
	p := ui.NewPage("📊", "آمار کد").Blank().Field("کد", ui.Code(string(cd.Slug)))
	p.Text("کل دریافت‌ها: " + ui.Int(int64(d.Total)) + " · کاربر یکتا: " + ui.Int(int64(d.UniqueUsers)))
	p.Text("24 ساعت: " + ui.Int(int64(d.Last24h)) + " · 7 روز: " + ui.Int(int64(d.Last7d)) + " · 30 روز: " + ui.Int(int64(d.Last30d)))
	if !d.LastAt.IsZero() {
		p.Text("آخرین دریافت: " + b.rel(d.LastAt))
	}
	if len(d.Daily) > 0 {
		var days []string
		for _, day := range d.Daily {
			days = append(days, ui.Int(int64(day.Count)))
		}
		p.Text("روزهای اخیر: " + strings.Join(days, " "))
	}
	s := p.Screen()
	s.Add(ui.Nav(ui.D("c", "o", string(cd.ID)))...)
	b.Render(ctx, c.Chat, c.MessageID, s)
	return CallbackAnswer{}
}

// ── S08b delete ────────────────────────────────────────────────────────────

// deliveriesOf counts what a code has delivered; 0 when it cannot be read.
func (b *Bot) deliveriesOf(ctx context.Context, id code.ID) int {
	if nums, ok := storeAs[codeNumbers](b); ok {
		if d, err := nums.DeliveriesForCode(ctx, id, 1); err == nil {
			return d.Total
		}
	}
	return 0
}

// deletePhrase is what an admin types to delete a busy code.
func deletePhrase(slug code.Slug) string { return "حذف " + string(slug) }

func (b *Bot) cmenuAskDelete(ctx context.Context, chat, editMsg, user int64, cd code.Code) CallbackAnswer {
	id := string(cd.ID)
	if n := b.deliveriesOf(ctx, cd.ID); n > typedDeleteOver {
		b.AskInput(ctx, inCodeDelete, chat, user, editMsg, ui.D("c", "m", id), map[string]string{"id": id, "slug": string(cd.Slug), "n": strconv.Itoa(n)})
		return CallbackAnswer{}
	}
	b.Render(ctx, chat, editMsg, b.deleteAsk(cd))
	return CallbackAnswer{}
}

// deleteAsk is the yes/no question.
func (b *Bot) deleteAsk(cd code.Code) ui.Screen {
	id := string(cd.ID)
	return ui.ConfirmDanger("🗑", "حذف کد",
		"کد "+ui.Code(string(cd.Slug))+" با "+countFa(len(cd.Items), "فایل")+" و آمارش پاک می‌شود. لینکِ آن دیگر کار نمی‌کند.",
		"این کار برگشت‌پذیر نیست.", "🗑 بله، حذف شود", ui.D("c", "xy", id), ui.D("c", "o", id))
}

func (b *Bot) cmenuDelete(ctx context.Context, chat, editMsg, user int64, cd code.Code) CallbackAnswer {
	id := string(cd.ID)
	// A busy code is never deleted by one tap, however the button got here.
	if n := b.deliveriesOf(ctx, cd.ID); n > typedDeleteOver {
		b.AskInput(ctx, inCodeDelete, chat, user, editMsg, ui.D("c", "m", id), map[string]string{"id": id, "slug": string(cd.Slug), "n": strconv.Itoa(n)})
		return CallbackAnswer{}
	}
	if err := b.store.DeleteCode(ctx, cd.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			b.Render(ctx, chat, editMsg, codeGone())
			return CallbackAnswer{}
		}
		b.log.Error("delete code", "err", err)
		b.Render(ctx, chat, editMsg, internalErr(ui.D("c", "xy", id)))
		return CallbackAnswer{}
	}
	b.Render(ctx, chat, editMsg, codeDeleted(cd.Slug))
	return CallbackAnswer{Text: "🗑 کد حذف شد"}
}

func codeDeleted(slug code.Slug) ui.Screen {
	return noteScreen("✅", "کد حذف شد", "کد "+ui.Code(string(slug))+" حذف شد.", []ui.Btn{ui.Cb("🗂 کدها", "c:l:all:0")})
}

var inCodeDelete = RegisterInput("code_delete", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(d map[string]string) ui.Screen {
		n, _ := strconv.Atoi(d["n"])
		p := ui.NewPage("🗑", "حذف کد").Blank().
			Text("این کد " + ui.Int(int64(n)) + " دریافت دارد. برای حذف، عبارت زیر را بنویسید:").
			Line(ui.Code(deletePhrase(code.Slug(d["slug"]))))
		return p.Screen([]ui.Btn{ui.Cb(ui.TextCancel, ui.InputCancel)})
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		want := deletePhrase(code.Slug(in.Data["slug"]))
		if strings.Join(strings.Fields(in.Text), " ") != want {
			return InputResult{Err: "عبارت درست نبود. چیزی حذف نشد؛ دوباره امتحان کنید."}
		}
		cd, ok := b.loadCodeByID(ctx, in.Data["id"])
		if !ok {
			s := codeGone()
			return InputResult{Done: &s}
		}
		if err := b.store.DeleteCode(ctx, cd.ID); err != nil && !errors.Is(err, store.ErrNotFound) {
			b.log.Error("delete code", "err", err)
			s := internalErr(ui.D("c", "x", in.Data["id"]))
			return InputResult{Done: &s}
		}
		s := codeDeleted(cd.Slug)
		return InputResult{Done: &s}
	},
})

// ── typed inputs (T01 to T05) ──────────────────────────────────────────────

func (b *Bot) cmenuAsk(ctx context.Context, c CallbackCtx, cd code.Code, field, extra string) CallbackAnswer {
	id := string(cd.ID)
	data := map[string]string{"id": id}
	var in Input
	back := ui.D("c", "o", id)
	switch field {
	case "fc":
		askFileCaption(ctx, b, c, cd, extra)
		return CallbackAnswer{}
	case "ti":
		in = inCodeTitle
	case "nm":
		in = inCodeRename
		data["slug"] = string(cd.Slug)
	case "pw":
		in = inCodePassword
		if cd.Gates.HasPassword() {
			data["haspw"] = "1"
		}
	case "cp":
		in, back = inCodeCap, ui.D("c", "p", id, "cp")
	case "lm":
		in, back = inCodePerUser, ui.D("c", "p", id, "cp")
	case "ad":
		in, back = inCodeAutoDel, ui.D("c", "p", id, "ad")
	case "ex":
		in, back = inCodeExpire, ui.D("c", "p", id, "ex")
	case "cv":
		hasVideo := false
		for _, it := range cd.Items {
			hasVideo = hasVideo || it.Kind == code.KindVideo
		}
		if !hasVideo {
			b.Render(ctx, c.Chat, c.MessageID, b.coverScreen(cd).WithNote("این کد ویدیو ندارد؛ کاور فقط برای ویدیو است."))
			return CallbackAnswer{}
		}
		in, back = inCodeCover, ui.D("c", "p", id, "cv")
	default:
		return CallbackAnswer{}
	}
	b.AskInput(ctx, in, c.Chat, c.User, c.MessageID, back, data)
	return CallbackAnswer{}
}

// codeInput builds the common typed input of the code page: load the code,
// let apply change it (or refuse with an HTML error), save, and show the page
// again with the new value.
func codeInput(name string, prompt func(map[string]string) ui.Screen, apply func(ctx context.Context, b *Bot, in InputCtx, cd *code.Code) (errHTML string)) Input {
	return RegisterInput(name, InputSpec{
		Perm:   admin.ManageCodes,
		Prompt: prompt,
		Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
			ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
			cd, ok := b.loadCodeByID(ctx, in.Data["id"])
			if !ok {
				s := codeGone()
				return InputResult{Done: &s}
			}
			if e := apply(ctx, b, in, &cd); e != "" {
				return InputResult{Err: e}
			}
			if msg := b.save(ctx, cd, ""); msg != "" {
				return InputResult{Err: msg}
			}
			s := b.codePageScreen(ctx, cd, in.Admin)
			return InputResult{Done: &s}
		},
	})
}

var inCodeTitle = codeInput("code_title",
	func(map[string]string) ui.Screen {
		return ui.Prompt("عنوان", "عنوانِ کد را بنویسید.", "بستهٔ تابستان", ui.InputCancel)
	},
	func(_ context.Context, _ *Bot, in InputCtx, cd *code.Code) string {
		t := strings.TrimSpace(in.Text)
		if t == "" {
			return "عنوان نمی‌تواند خالی باشد."
		}
		if n := len([]rune(t)); n > 200 {
			return "عنوان تا 200 نویسه است."
		}
		cd.Title = t
		return ""
	})

var inCodePassword = codeInput("code_password",
	func(d map[string]string) ui.Screen {
		s := ui.PromptIcon("🔑", "رمز", "رمزِ جدید را بنویسید.", "gold2026", ui.InputCancel)
		if d["haspw"] == "1" {
			s.Text = strings.Replace(s.Text, "رمزِ جدید را بنویسید.", "رمزِ جدید را بنویسید. برای برداشتن رمز، دکمهٔ زیر.", 1)
			s.Rows = append([][]ui.Btn{{ui.Cb("🗑 برداشتن رمز", ui.D("c", "s", d["id"], "pw", "off"))}}, s.Rows...)
		}
		return s
	},
	func(_ context.Context, _ *Bot, in InputCtx, cd *code.Code) string {
		if strings.TrimSpace(in.Text) == "" {
			return "رمز نمی‌تواند خالی باشد."
		}
		h, err := gate.HashPassword(in.Text)
		if err != nil {
			return html.EscapeString(err.Error())
		}
		cd.Gates.PasswordHash = h
		return ""
	})

var inCodeCap = codeInput("code_cap",
	func(map[string]string) ui.Screen {
		return ui.PromptIcon("🔢", "سقف کل", "سقفِ کلِ دریافت‌ها را بنویسید؛ 0 یعنی نامحدود.", "500", ui.InputCancel)
	},
	func(_ context.Context, _ *Bot, in InputCtx, cd *code.Code) string {
		n, ok := parseCount(in.Text)
		if !ok {
			return msgNotANumber
		}
		cd.Gates.MaxTotalDeliveries = n
		return ""
	})

var inCodePerUser = codeInput("code_per_user",
	func(map[string]string) ui.Screen {
		return ui.PromptIcon("🔢", "سقف هر کاربر", "هر کاربر چند بار می‌تواند بگیرد؟ 0 یعنی نامحدود.", "2", ui.InputCancel)
	},
	func(_ context.Context, _ *Bot, in InputCtx, cd *code.Code) string {
		n, ok := parseCount(in.Text)
		if !ok {
			return msgNotANumber
		}
		cd.Gates.MaxDownloadsPerUser = n
		return ""
	})

var inCodeAutoDel = codeInput("code_autodel",
	func(map[string]string) ui.Screen {
		return ui.PromptIcon("⏱", "حذف خودکار", "بعد از چند ثانیه فایل‌ها پاک شوند؟ 0 یعنی خاموش.", "90", ui.InputCancel)
	},
	func(_ context.Context, _ *Bot, in InputCtx, cd *code.Code) string {
		m, ok := parseCount(in.Text)
		if !ok {
			return msgNotANumber
		}
		if m > code.MaxAutoDeleteSeconds {
			return "حداکثر 48 ساعت (172,800 ثانیه). عددِ کوچک‌تری بنویسید."
		}
		cd.Gates.AutoDeleteAfter = time.Duration(m) * time.Second
		return ""
	})

var inCodeExpire = codeInput("code_expire",
	func(map[string]string) ui.Screen {
		return ui.PromptIcon("📅", "انقضا", "بعد از چند ساعت کد منقضی شود؟ 0 یعنی بدون انقضا.", "48", ui.InputCancel)
	},
	func(_ context.Context, b *Bot, in InputCtx, cd *code.Code) string {
		h, ok := parseCount(in.Text)
		if !ok || h > 24*365*10 {
			return msgNotANumber
		}
		if h == 0 {
			cd.Gates.ExpiresAt = time.Time{}
		} else {
			cd.Gates.ExpiresAt = b.now().Add(time.Duration(h) * time.Hour)
		}
		return ""
	})

var inCodeCover = RegisterInput("code_cover", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("🖼", "کاور", "یک عکس بفرستید تا کاورِ ویدیوها شود.", "", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		if len(in.Msg.Photo) == 0 {
			return InputResult{Err: "عکس بفرستید، نه فایل."}
		}
		cd, ok := b.loadCodeByID(ctx, in.Data["id"])
		if !ok {
			s := codeGone()
			return InputResult{Done: &s}
		}
		ref := in.Msg.Photo[len(in.Msg.Photo)-1]
		cover := code.Cover{FileID: ref.FileID, FileUniqueID: ref.FileUniqueID, TokenFingerprint: b.fingerprint}
		n := 0
		for i := range cd.Items {
			if cd.Items[i].Kind == code.KindVideo {
				cd.Items[i].Cover = cover
				n++
			}
		}
		if n == 0 {
			return InputResult{Err: "این کد ویدیو ندارد؛ کاور فقط برای ویدیو است."}
		}
		if msg := b.save(ctx, cd, ""); msg != "" {
			return InputResult{Err: msg}
		}
		s := b.coverScreen(cd)
		return InputResult{Done: &s, KeepReply: true}
	},
})

// T02 rename: its own handler, because the store renames under the row lock.
var inCodeRename = RegisterInput("code_rename", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.Prompt("نام کد", "نامِ تازهٔ کد را بنویسید؛ حرف انگلیسی، عدد، - و _", "summer-pack", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		cd, ok := b.loadCodeByID(ctx, in.Data["id"])
		if !ok {
			s := codeGone()
			return InputResult{Done: &s}
		}
		to, err := code.ParseNewSlug(in.Text)
		if errors.Is(err, code.ErrReservedSlug) {
			return InputResult{Err: html.EscapeString(msgReservedCode)}
		}
		if err != nil {
			return InputResult{Err: "نام کد فقط حرف انگلیسی، عدد، - و _ دارد؛ تا 64 نویسه. مثلاً " + ui.Code("summer-pack") + "."}
		}
		if to == cd.Slug {
			return InputResult{Err: "این همان نامِ فعلی است. نامِ دیگری بنویسید."}
		}
		rn, ok := storeAs[codeRenamer](b)
		if !ok {
			s := unavailableScreen()
			return InputResult{Done: &s}
		}
		if err := rn.RenameCode(ctx, cd.ID, to); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return InputResult{Err: "این نام قبلاً استفاده شده. نامِ دیگری بنویسید؛ مثلاً " + ui.Code("summer-2") + "."}
			}
			b.log.Error("rename code", "err", err)
			return InputResult{Err: html.EscapeString(plainText(msgTryLater))}
		}
		cd.Slug = to
		s := b.codePageScreen(ctx, cd, in.Admin).WithNote("نام کد عوض شد؛ لینکِ قبلی دیگر کار نمی‌کند.")
		return InputResult{Done: &s}
	},
})

var _ = fmt.Sprint
