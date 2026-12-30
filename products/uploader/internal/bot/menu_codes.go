package bot

import (
	"context"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// S05 the code list, S05a the search, the folder filter and the "c:" router.
// Callback data (spec section 6), <id> is code.ID:
//
//	c:l:<filter>:<page>   list; filter = all | d (stopped) | s (the saved search) | n (no folder) | f<folder>
//	c:o:<id>              the code page          c:t:<id>:<pr|en|ca>   toggles
//	c:p:<id>:<field>      pickers                c:s:<id>:<field>:<v>  set a value
//	c:i:<id>:<field>      typed input            c:m:<id>  more   c:x:<id>  c:xy:<id>  delete
//	c:f:<id>:<page>       files                  c:fi c:fu c:fd c:fr c:fry  one file
//	c:ad:<id>             add files   c:st:<id> code stats   c:sr search   c:ff folder filter   c:rp reports

const listPerPage = 8

type codeLister interface {
	CodesList(ctx context.Context, f store.CodeFilter, offset, limit int) ([]store.CodeRow, int, error)
}

func init() {
	RegisterCallback("c:", Callback{Perm: admin.ManageCodes, Run: cCallback})

	RegisterShortcut("codes", Shortcut{Perm: admin.ManageCodes, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.codeListScreen(ctx, c.User, "all", 0)
	}})
	// Every command that works on one code, typed with no code at all, shows
	// the list to pick it from (never a usage line: spec section 5).
	pick := func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.codeListScreen(ctx, c.User, "all", 0)
	}
	for _, n := range []string{"attach", "title", "rename", "link", "sendme", "codestats", "caption", "rm", "move",
		"protect", "cap", "capabove", "cover", "delivery", "lock", "unlock", "password", "limit", "expire",
		"autodel", "enable", "disable", "delete", "info"} {
		RegisterShortcut(n, Shortcut{Perm: admin.ManageCodes, Open: pick})
	}
	RegisterShortcut("setlock", Shortcut{Perm: admin.ManageSettings, Open: func(ctx context.Context, b *Bot, c CmdContext) ui.Screen {
		return b.glListScreen(ctx, 0)
	}})
}

// cCallback is the router of the "c:" domain: the first word of the argument
// is the verb. An unknown verb is a stale button and is answered silently.
func cCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	parts := strings.Split(c.Arg, ":")
	verb, args := parts[0], parts[1:]
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	switch verb {
	case "l":
		page, _ := strconv.Atoi(arg(1))
		show(b.codeListScreen(ctx, c.User, arg(0), page))
	case "sr":
		b.AskInput(ctx, inCodeSearch, c.Chat, c.User, c.MessageID, "c:l:all:0", nil)
	case "ff":
		page, _ := strconv.Atoi(arg(0))
		show(b.codeFolderFilterScreen(ctx, page))
	case "rp":
		if !b.openRoute(ctx, c.Chat, c.User, c.MessageID, "st:rp") {
			return CallbackAnswer{Text: "گزارش‌ها از بخش آمار باز می‌شود.", Alert: true}
		}
	case "ad":
		return b.cmenuAddFiles(ctx, c, arg(0))
	case "o", "t", "p", "s", "i", "m", "x", "xy", "xt", "st":
		return b.codePageRoute(ctx, c, verb, args)
	case "f", "fi", "fu", "fd", "fr", "fry":
		return b.codeFilesRoute(ctx, c, verb, args)
	}
	return CallbackAnswer{}
}

// ── S05 the list ───────────────────────────────────────────────────────────

// listFilter is a parsed filter token.
type listFilter struct {
	token  string
	filter store.CodeFilter
	query  string
	folder string
	title  string // the line under the title for a narrowed list
	empty  string // what an empty list says
}

func (b *Bot) parseListFilter(ctx context.Context, user int64, tok string) listFilter {
	f := listFilter{token: tok, empty: "هنوز کدی نساخته‌اید."}
	switch {
	case tok == "d":
		f.filter.Disabled = true
		f.title = "فقط کدهای غیرفعال"
		f.empty = "کد غیرفعالی ندارید."
	case tok == "n":
		none := ""
		f.filter.Folder = &none
		f.title = "کدهای بدون پوشه"
		f.empty = "همهٔ کدها در پوشه‌اند."
	case tok == "s":
		f.query = strings.TrimSpace(b.recallText("q", user))
		if f.query == "" {
			f.token = "all"
			f.empty = "هنوز کدی نساخته‌اید."
			break
		}
		f.filter.Query = f.query
		f.title = "نتیجهٔ «" + ui.Code(f.query) + "»"
		f.empty = "کدی با «" + ui.Code(f.query) + "» پیدا نشد. نام را کوتاه‌تر بنویسید."
	case strings.HasPrefix(tok, "f") && len(tok) > 1 && ui.ValidArg(tok[1:]):
		id := tok[1:]
		f.folder = id
		f.filter.Folder = &id
		f.title = "پوشه: " + html.EscapeString(b.folderTitle(ctx, id))
		f.empty = "این پوشه کدی ندارد."
	default:
		f.token = "all"
	}
	return f
}

// codeListScreen is S05 for filter token tok and the 0-based page.
func (b *Bot) codeListScreen(ctx context.Context, user int64, tok string, page int) ui.Screen {
	lister, ok := storeAs[codeLister](b)
	if !ok {
		return unavailableScreen()
	}
	f := b.parseListFilter(ctx, user, tok)
	_, total, err := lister.CodesList(ctx, f.filter, 0, 1)
	if err != nil {
		b.log.Error("list codes", "err", err)
		return internalErr(ui.D("c", "l", f.token, strconv.Itoa(page)))
	}
	pages := ui.Pages(total, listPerPage)
	page = ui.Clamp(page, pages)
	rows, _, err := lister.CodesList(ctx, f.filter, page*listPerPage, listPerPage)
	if err != nil {
		b.log.Error("list codes", "err", err)
		return internalErr(ui.D("c", "l", f.token, strconv.Itoa(page)))
	}
	back := "a:h"
	if f.folder != "" {
		back = "fd:l:" + f.folder + ":0"
	}

	if total == 0 {
		p := ui.NewPage("🗂", "کدها").Blank().Line(f.empty)
		s := p.Screen()
		switch {
		case f.token == "all":
			s.Add(ui.Primary("➕ آپلود جدید", "n:go"))
		default:
			s.Add(ui.Cb("🗂 همهٔ کدها", "c:l:all:0"))
		}
		s.Add(ui.Nav("")...)
		return s
	}

	p := ui.NewPage("🗂", "کدها")
	if f.title != "" {
		p.Line(f.title + " — " + countFa(total, "کد"))
		p.Text(ui.PageOf(page, pages))
	} else {
		p.Text(ui.PageOf(page, pages) + " · " + countFa(total, "کد"))
	}
	p.Blank()
	for i, r := range rows {
		line := strconv.Itoa(i+1) + ". " + ui.Code(string(r.Slug))
		if r.Title != "" && r.Title != string(r.Slug) {
			line += " · " + html.EscapeString(shorten(r.Title, 24))
		}
		line += " · " + countFa(r.Items, "فایل") + " · " + countFa(r.Deliveries, "دریافت")
		if !r.Enabled {
			line += " " + "🔴"
		}
		p.Line(line)
	}
	p.Hint("شمارهٔ کد را بزنید.")

	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.NumberChips(len(rows), func(i int) string { return ui.D("c", "o", string(rows[i].ID)) })...)
	s.Add(ui.Pager(page, pages, "c:l:"+f.token+":")...)
	s.Add(ui.Cb("🔍 جستجوی کد", "c:sr"), ui.Cb("📁 فیلتر پوشه", "c:ff"))
	var extra []ui.Btn
	if n := b.openReportCount(ctx); n > 0 {
		extra = append(extra, ui.Cb("⚠️ گزارش‌ها ("+ui.Int(int64(n))+")", "c:rp"))
	}
	if f.token == "all" {
		extra = append(extra, ui.Cb("⏸ غیرفعال‌ها", "c:l:d:0"))
	} else {
		extra = append(extra, ui.Cb("🗂 همهٔ کدها", "c:l:all:0"))
	}
	s.Add(extra...)
	s.Add(ui.Nav(back)...)
	return s
}

// ── S05a the search ────────────────────────────────────────────────────────

var inCodeSearch = RegisterInput("code_search", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.PromptIcon("🔍", "جستجوی کد", "بخشی از نام یا عنوانِ کد را بنویسید.", "summer", ui.InputCancel)
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		q := strings.TrimSpace(in.Text)
		if q == "" {
			return InputResult{Err: "چیزی ننوشتید. بخشی از نام یا عنوان را بنویسید."}
		}
		if r := []rune(q); len(r) > 64 {
			q = string(r[:64])
		}
		b.rememberText("q", in.User, q)
		s := b.codeListScreen(ctx, in.User, "s", 0)
		return InputResult{Done: &s}
	},
})

// ── the folder filter ──────────────────────────────────────────────────────

// codeFolderFilterScreen lets the admin choose which folder's codes to list.
func (b *Bot) codeFolderFilterScreen(ctx context.Context, page int) ui.Screen {
	return b.folderPickScreen(ctx, folderPick{
		Icon: "📁", Title: "فیلتر پوشه", Line: "کدهای کدام پوشه را ببینید؟",
		Page: page, PagerPrefix: "c:ff:",
		Choose:   func(id string) string { return ui.D("c", "l", "f"+id, "0") },
		RootText: "📁 بدون پوشه", RootData: "c:l:n:0",
		Back: "c:l:all:0",
	})
}
