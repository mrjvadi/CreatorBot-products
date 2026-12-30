package bot

import (
	"context"
	"errors"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// S14 the folders, S15 one folder, and the picker the code screens reuse.
//
//	fd:l:<id|->:<page>    list (- = the top level)       fd:new:<parent|->   new folder (input)
//	fd:i:<id>:nm          rename (input)                 fd:mv:<id>[:<page>] fd:mvy:<id>:<parent|->  move
//	fd:ord:<id>           place among siblings           fd:ordy:<id>:<first|up|down|last>
//	fd:rm:<id>            delete question                fd:y:<mode>:<id> / fd:n   (older buttons keep working)

const foPerPage = 8

func init() {
	RegisterShortcut("folder", Shortcut{Perm: admin.ManageCodes, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.foListScreen(ctx, "-", 0)
	}})
}

// folderTitle reads a folder's name ("" when it is gone).
func (b *Bot) folderTitle(ctx context.Context, id string) string {
	fs, ok := b.folderAdmin()
	if !ok {
		return id
	}
	v, err := fs.FolderTree(ctx)
	if err != nil {
		return id
	}
	for _, r := range v.Folders {
		if r.ID == id {
			return r.Title
		}
	}
	return id
}

// ── the picker ─────────────────────────────────────────────────────────────

type folderPick struct {
	Icon, Title, Line string
	Page              int
	PagerPrefix       string
	Choose            func(folderID string) string
	RootText          string // an extra «no folder» button, when set
	RootData          string
	Exclude           map[string]bool
	Back              string
}

// folderPickScreen is a numbered list of the folders (their full paths) with a
// number button each, for "choose a folder".
func (b *Bot) folderPickScreen(ctx context.Context, pk folderPick) ui.Screen {
	fs, ok := b.folderAdmin()
	if !ok {
		return noteScreen("⚠️", "پوشه‌ها", msgFolderUnavailable)
	}
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return internalErr(ui.HomeData)
	}
	var flat []code.FlatFolder
	for _, f := range tree.Flatten() {
		if !pk.Exclude[f.ID] {
			flat = append(flat, f)
		}
	}
	pages := ui.Pages(len(flat), foPerPage)
	page := ui.Clamp(pk.Page, pages)
	p := ui.NewPage(pk.Icon, pk.Title).Blank().Text(pk.Line)
	from := page * foPerPage
	to := min(from+foPerPage, len(flat))
	if len(flat) == 0 {
		if len(pk.Exclude) > 0 {
			p.Text("پوشهٔ دیگری برای انتخاب نیست.")
		} else {
			p.Text("هنوز پوشه‌ای ندارید.")
		}
	}
	for i := from; i < to; i++ {
		p.Line(strconv.Itoa(i-from+1) + ". " + foPathText(tree, flat[i].ID))
	}
	if pages > 1 {
		p.Text(ui.PageOf(page, pages))
	}
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(to-from, func(i int) string { return pk.Choose(flat[from+i].ID) })...)
	s.Add(ui.Pager(page, pages, pk.PagerPrefix)...)
	if pk.RootText != "" {
		s.Add(ui.Cb(pk.RootText, pk.RootData))
	}
	if len(flat) == 0 {
		s.Add(ui.Primary("➕ پوشهٔ جدید", "fd:new:-"))
	}
	s.Add(ui.Nav(pk.Back)...)
	return s
}

// ── S14 / S15 ──────────────────────────────────────────────────────────────

func (b *Bot) foListScreen(ctx context.Context, id string, page int) ui.Screen {
	fs, ok := b.folderAdmin()
	if !ok {
		return noteScreen("⚠️", "پوشه‌ها", msgFolderUnavailable)
	}
	v, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return internalErr(ui.D("fd", "l", id, strconv.Itoa(page)))
	}
	counts := map[string]int{}
	for _, r := range v.Folders {
		counts[r.ID] = r.Codes
	}
	if id == "-" || id == "" {
		return b.foRootScreen(v, tree, counts, page)
	}
	f, found := tree.Get(id)
	if !found {
		return noteScreen("⚠️", "پوشه پیدا نشد", "این پوشه دیگر وجود ندارد؛ شاید حذف شده.", []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")})
	}
	subs := tree.Children(id)
	where := "بالاترین سطح"
	if f.ParentID != "" {
		where = foPathText(tree, f.ParentID)
	}
	p := ui.NewPage("📁", "پوشه").Blank().FieldText("نام", f.Title)
	p.Line("در: " + where + " · " + countFa(counts[id], "کد") + " · " + countFa(len(subs), "زیرپوشه"))
	var chips []ui.Btn
	if len(subs) > 0 {
		p.Blank()
		for i, sid := range subs {
			if i == 4 {
				p.Text("و " + ui.Int(int64(len(subs)-4)) + " زیرپوشهٔ دیگر")
				break
			}
			sf, _ := tree.Get(sid)
			p.Line(strconv.Itoa(i+1) + ". 📁 " + html.EscapeString(shorten(sf.Title, 24)) + " · " + countFa(counts[sid], "کد"))
			chips = append(chips, ui.Cb(strconv.Itoa(i+1), ui.D("fd", "l", sid, "0")))
		}
	}
	if codes, err := fs.FolderCodes(ctx, id); err == nil && len(codes) > 0 {
		p.Blank()
		for i, c := range codes {
			if i == 4 {
				p.Text("و " + ui.Int(int64(len(codes)-4)) + " کد دیگر")
				break
			}
			line := "• " + ui.Code(string(c.Slug))
			if c.Title != "" && c.Title != string(c.Slug) {
				line += " · " + html.EscapeString(shorten(c.Title, 22))
			}
			p.Line(line)
		}
	}
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(len(chips), func(i int) string { return chips[i].Data })...)
	s.Add(ui.Cb("🗂 کدهای پوشه", ui.D("c", "l", "f"+id, "0")), ui.Cb("➕ زیرپوشه", ui.D("fd", "new", id)))
	s.Add(ui.Cb("✏️ تغییر نام", ui.D("fd", "i", id, "nm")), ui.Cb("📁 انتقال پوشه", ui.D("fd", "mv", id)))
	s.Add(ui.Cb("🔢 جایگاه", ui.D("fd", "ord", id)), ui.Danger("🗑 حذف پوشه", ui.D("fd", "rm", id)))
	back := "fd:l:-:0"
	if f.ParentID != "" {
		back = ui.D("fd", "l", f.ParentID, "0")
	}
	s.Add(ui.Nav(back)...)
	return s
}

func (b *Bot) foRootScreen(v store.FolderTreeView, tree code.Tree, counts map[string]int, page int) ui.Screen {
	top := tree.Children("")
	if len(top) == 0 {
		p := ui.NewPage("📁", "پوشه‌ها").Blank().Text("هنوز پوشه‌ای ندارید. با پوشه، کدها را دسته‌بندی کنید.")
		s := p.Screen()
		s.Add(ui.Primary("➕ پوشهٔ جدید", "fd:new:-"))
		s.Add(ui.Nav("a:h")...)
		return s
	}
	pages := ui.Pages(len(top), foPerPage)
	page = ui.Clamp(page, pages)
	from := page * foPerPage
	to := min(from+foPerPage, len(top))
	p := ui.NewPage("📁", "پوشه‌ها").Blank().Text(countFa(len(top), "پوشه") + " در بالاترین سطح.")
	for i := from; i < to; i++ {
		f, _ := tree.Get(top[i])
		line := strconv.Itoa(i-from+1) + ". " + html.EscapeString(shorten(f.Title, 24)) + " · " + countFa(counts[f.ID], "کد")
		if n := len(tree.Children(f.ID)); n > 0 {
			line += " · " + countFa(n, "زیرپوشه")
		}
		p.Line(line)
	}
	p.Text("بدون پوشه · " + countFa(v.RootCodes, "کد"))
	if pages > 1 {
		p.Text(ui.PageOf(page, pages))
	}
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(to-from, func(i int) string { return ui.D("fd", "l", top[from+i], "0") })...)
	s.Add(ui.Pager(page, pages, "fd:l:-:")...)
	s.Add(ui.Primary("➕ پوشهٔ جدید", "fd:new:-"), ui.Cb("🗂 کدهای بدون پوشه", "c:l:n:0"))
	s.Add(ui.Nav("a:h")...)
	return s
}

// ── the router ─────────────────────────────────────────────────────────────

func fdMenu(ctx context.Context, b *Bot, c CallbackCtx, parts []string) CallbackAnswer {
	verb := parts[0]
	arg := func(i int) string {
		if i+1 < len(parts) {
			return parts[i+1]
		}
		return ""
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	fs, ok := b.folderAdmin()
	if !ok {
		return CallbackAnswer{Text: plainText(msgFolderUnavailable), Alert: true}
	}
	gone := func() CallbackAnswer {
		show(noteScreen("⚠️", "پوشه پیدا نشد", "این پوشه دیگر وجود ندارد؛ شاید حذف شده.", []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")}))
		return CallbackAnswer{}
	}
	switch verb {
	case "l":
		page, _ := strconv.Atoi(arg(1))
		show(b.foListScreen(ctx, arg(0), page))
	case "new":
		parent := arg(0)
		if parent == "" {
			parent = "-"
		}
		back := "fd:l:-:0"
		if parent != "-" {
			back = ui.D("fd", "l", parent, "0")
		}
		b.AskInput(ctx, inFolderNew, c.Chat, c.User, c.MessageID, back, map[string]string{"parent": parent})
	case "i":
		if arg(1) != "nm" {
			return CallbackAnswer{}
		}
		_, tree, msg := b.foTree(ctx, fs)
		if msg != "" {
			return CallbackAnswer{Text: plainText(msg), Alert: true}
		}
		if _, found := tree.Get(arg(0)); !found {
			return gone()
		}
		b.AskInput(ctx, inFolderRename, c.Chat, c.User, c.MessageID, ui.D("fd", "l", arg(0), "0"), map[string]string{"id": arg(0)})
	case "mv":
		_, tree, msg := b.foTree(ctx, fs)
		if msg != "" {
			return CallbackAnswer{Text: plainText(msg), Alert: true}
		}
		id := arg(0)
		if _, found := tree.Get(id); !found {
			return gone()
		}
		page, _ := strconv.Atoi(arg(1))
		excl := map[string]bool{}
		for _, sid := range tree.Subtree(id) {
			excl[sid] = true
		}
		show(b.folderPickScreen(ctx, folderPick{
			Icon: "📁", Title: "انتقال پوشه", Line: "پوشه به داخل کدام پوشه برود؟",
			Page: page, PagerPrefix: "fd:mv:" + id + ":",
			Choose:   func(pid string) string { return ui.D("fd", "mvy", id, pid) },
			RootText: "📁 بالاترین سطح", RootData: ui.D("fd", "mvy", id, "-"),
			Exclude: excl, Back: ui.D("fd", "l", id, "0"),
		}))
	case "mvy":
		id, parent := arg(0), arg(1)
		if parent == "-" {
			parent = ""
		}
		if _, err := fs.MoveFolder(ctx, id, parent); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return gone()
			}
			return CallbackAnswer{Text: plainText(b.foError(err)), Alert: true}
		}
		show(b.foListScreen(ctx, id, 0))
		return CallbackAnswer{Text: "📁 پوشه منتقل شد"}
	case "ord":
		show(b.foOrderScreen(ctx, fs, arg(0)))
	case "ordy":
		return b.foSetOrder(ctx, c, fs, arg(0), arg(1))
	case "rm":
		show(b.foDeleteScreen(ctx, fs, arg(0)))
	}
	return CallbackAnswer{}
}

func (b *Bot) foOrderScreen(ctx context.Context, fs folderAdminStore, id string) ui.Screen {
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return internalErr(ui.D("fd", "ord", id))
	}
	f, found := tree.Get(id)
	if !found {
		return noteScreen("⚠️", "پوشه پیدا نشد", "این پوشه دیگر وجود ندارد؛ شاید حذف شده.", []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")})
	}
	sibs := tree.Children(f.ParentID)
	pos := 0
	for i, sid := range sibs {
		if sid == id {
			pos = i + 1
		}
	}
	p := ui.NewPage("🔢", "جایگاه پوشه").Blank().FieldText("پوشه", f.Title).
		Text("جایگاه: " + ui.Int(int64(pos)) + " از " + ui.Int(int64(len(sibs))) + " هم‌سطح")
	s := p.Screen()
	s.Add(ui.Cb("⬆️ اول", ui.D("fd", "ordy", id, "first")), ui.Cb("⬆️ یکی بالاتر", ui.D("fd", "ordy", id, "up")))
	s.Add(ui.Cb("⬇️ یکی پایین‌تر", ui.D("fd", "ordy", id, "down")), ui.Cb("⬇️ آخر", ui.D("fd", "ordy", id, "last")))
	s.Add(ui.Nav(ui.D("fd", "l", id, "0"))...)
	return s
}

func (b *Bot) foSetOrder(ctx context.Context, c CallbackCtx, fs folderAdminStore, id, how string) CallbackAnswer {
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return CallbackAnswer{Text: plainText(msg), Alert: true}
	}
	f, found := tree.Get(id)
	if !found {
		b.Render(ctx, c.Chat, c.MessageID, noteScreen("⚠️", "پوشه پیدا نشد", "این پوشه دیگر وجود ندارد؛ شاید حذف شده.", []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")}))
		return CallbackAnswer{}
	}
	sibs := tree.Children(f.ParentID)
	at := 0
	for i, sid := range sibs {
		if sid == id {
			at = i
		}
	}
	to := at
	switch how {
	case "first":
		to = 0
	case "up":
		to = max(0, at-1)
	case "down":
		to = min(len(sibs)-1, at+1)
	case "last":
		to = len(sibs) - 1
	default:
		return CallbackAnswer{}
	}
	if to != at {
		if err := fs.PlaceFolder(ctx, id, to+1); err != nil {
			return CallbackAnswer{Text: plainText(b.foError(err)), Alert: true}
		}
	}
	b.Render(ctx, c.Chat, c.MessageID, b.foOrderScreen(ctx, fs, id))
	return CallbackAnswer{Text: "🔢 جایگاه ذخیره شد"}
}

// foDeleteScreen is the question before a folder goes: nothing inside, or what
// happens to the folders and codes inside. A code is never deleted.
func (b *Bot) foDeleteScreen(ctx context.Context, fs folderAdminStore, id string) ui.Screen {
	v, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return internalErr(ui.D("fd", "rm", id))
	}
	f, found := tree.Get(id)
	if !found {
		return noteScreen("⚠️", "پوشه پیدا نشد", "این پوشه دیگر وجود ندارد؛ شاید حذف شده.", []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")})
	}
	codes := 0
	for _, r := range v.Folders {
		if r.ID == id {
			codes = r.Codes
		}
	}
	subs := len(tree.Subtree(id)) - 1
	back := ui.D("fd", "l", id, "0")
	if subs == 0 && codes == 0 {
		return ui.ConfirmDanger("🗑", "حذف پوشه", "پوشهٔ «"+html.EscapeString(f.Title)+"» خالی است و حذف می‌شود.", "",
			"🗑 بله، حذف شود", ui.D("fd", "y", string(code.DeleteForbid), id), back)
	}
	p := ui.NewPage("🗑", "حذف پوشه").Blank().
		Line("پوشهٔ «" + html.EscapeString(f.Title) + "» " + countFa(subs, "زیرپوشه") + " و " + countFa(codes, "کد") + " دارد.").
		Text("کدها هرگز پاک نمی‌شوند؛ یک سطح بالا می‌روند.")
	s := p.Screen()
	s.Add(ui.Danger("🗑 فقط این پوشه", ui.D("fd", "y", string(code.DeleteToParent), id)))
	if subs > 0 {
		s.Add(ui.Cb("🗑 پوشه و زیرپوشه‌ها", ui.D("fd", "y", string(code.DeleteCascade), id)))
	}
	s.Add(ui.Cb(ui.TextNo, back))
	return s
}

// ── inputs ─────────────────────────────────────────────────────────────────

var inFolderNew = RegisterInput("folder_new", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("📁", "پوشهٔ جدید", "نامِ پوشه را بنویسید.", "فیلم‌ها", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		fs, ok := b.folderAdmin()
		if !ok {
			s := noteScreen("⚠️", "پوشه‌ها", msgFolderUnavailable)
			return InputResult{Done: &s}
		}
		parent := in.Data["parent"]
		if parent == "-" {
			parent = ""
		}
		f, err := fs.CreateFolder(ctx, strings.TrimSpace(in.Text), parent)
		if err != nil {
			return InputResult{Err: b.foError(err)}
		}
		s := b.foListScreen(ctx, f.ID, 0)
		return InputResult{Done: &s}
	},
})

var inFolderRename = RegisterInput("folder_rename", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("📁", "تغییر نام پوشه", "نامِ تازهٔ پوشه را بنویسید.", "فیلم‌های 1405", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		fs, ok := b.folderAdmin()
		if !ok {
			s := noteScreen("⚠️", "پوشه‌ها", msgFolderUnavailable)
			return InputResult{Done: &s}
		}
		if _, err := fs.RenameFolder(ctx, in.Data["id"], strings.TrimSpace(in.Text)); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				s := b.foListScreen(ctx, in.Data["id"], 0)
				return InputResult{Done: &s}
			}
			return InputResult{Err: b.foError(err)}
		}
		s := b.foListScreen(ctx, in.Data["id"], 0)
		return InputResult{Done: &s}
	},
})
