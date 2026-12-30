package bot

import (
	"context"
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Folders, the admin side (Lane F). Everything here is also in the panel
// (pages/folders); both go through the same store methods.
//
//	/folder ls [folder]                  the tree, or one folder with its codes
//	/folder new <parent|root> <title>    create
//	/folder rename <folder> <title>
//	/folder mv <folder> <parent|root>    move a folder
//	/folder order <folder> <position>    place among its siblings (1 = first)
//	/folder rm <folder> [parent|cascade] delete (asks first); a code is never deleted
//	/folder move <code> [<code>...] <folder|root>   put codes in a folder
//
// "move" is for codes; /move (Lane A) reorders the files of one code.
// A <folder> is its id (from /folder ls), a Parent/Child path, or a title that
// is unique. "root" (or -) is the top level.

type folderAdminStore interface {
	FolderTree(ctx context.Context) (store.FolderTreeView, error)
	CreateFolder(ctx context.Context, title, parent string) (store.FolderRow, error)
	RenameFolder(ctx context.Context, id, title string) (store.FolderRow, error)
	MoveFolder(ctx context.Context, id, parent string) (store.FolderRow, error)
	PlaceFolder(ctx context.Context, id string, position int) error
	DeleteFolder(ctx context.Context, id string, mode code.DeleteMode) (store.DeleteResult, error)
	MoveCodes(ctx context.Context, ids []code.ID, folder string) (int, error)
	FolderCodes(ctx context.Context, folder string) ([]store.FolderCode, error)
}

func (b *Bot) folderAdmin() (folderAdminStore, bool) { return storeAs[folderAdminStore](b) }

func init() {
	RegisterCommand("folder", Command{Perm: admin.ManageCodes, Run: cmdFolder})
	RegisterCallback("fd:", Callback{Perm: admin.ManageCodes, Run: fdCallback})
}

const msgFolderUnavailable = "پوشه‌ها در این نسخه در دسترس نیست."

func usageFolder() string {
	return html.EscapeString(strings.Join([]string{
		"پوشه‌ها:",
		"/folder ls [پوشه] — درخت پوشه‌ها یا محتوای یک پوشه",
		"/folder new «پدر|root» «عنوان» — ساخت پوشه",
		"/folder rename «پوشه» «عنوان»",
		"/folder mv «پوشه» «پدر|root» — جابه‌جایی پوشه",
		"/folder order «پوشه» «جایگاه» — ترتیب بین هم‌سطح‌ها (1 = اول)",
		"/folder rm «پوشه» [parent|cascade] — حذف (قبلش می‌پرسد؛ کدها هرگز حذف نمی‌شوند)",
		"/folder move «کد» [«کد»...] «پوشه|root» — گذاشتن کد در پوشه",
		"پوشه: شناسه (از ls)، مسیر Parent/Child یا عنوانِ یکتا. root = بالاترین سطح.",
	}, "\n"))
}

func cmdFolder(ctx context.Context, b *Bot, c CmdContext) string {
	fs, ok := b.folderAdmin()
	if !ok {
		return msgFolderUnavailable
	}
	if len(c.Args) == 0 {
		return usageFolder()
	}
	sub, args := strings.ToLower(c.Args[0]), c.Args[1:]
	switch sub {
	case "ls", "list":
		if len(args) == 0 {
			b.Render(ctx, c.Chat, 0, b.foListScreen(ctx, "-", 0))
			return ""
		}
		return b.foLs(ctx, fs, args)
	case "new", "add":
		return b.foNew(ctx, fs, args)
	case "rename":
		return b.foRename(ctx, fs, args)
	case "mv":
		return b.foMv(ctx, fs, args)
	case "order":
		return b.foOrder(ctx, fs, args)
	case "rm", "del":
		return b.foAskRemove(ctx, fs, c.Chat, args)
	case "move":
		return b.foMoveCodes(ctx, fs, args)
	}
	return usageFolder()
}

// foTree loads the tree and resolves a typed reference.
func (b *Bot) foTree(ctx context.Context, fs folderAdminStore) (store.FolderTreeView, code.Tree, string) {
	v, err := fs.FolderTree(ctx)
	if err != nil {
		b.log.Error("folders", "err", err)
		return v, code.Tree{}, msgTryLater
	}
	fl := make([]code.Folder, len(v.Folders))
	for i, r := range v.Folders {
		fl[i] = r.Folder
	}
	return v, code.NewTree(fl), ""
}

func isRootWord(s string) bool {
	switch strings.ToLower(s) {
	case "root", "-", "ریشه", "بالا":
		return true
	}
	return false
}

// foRef turns what was typed into a folder id. "" is the root, but only when
// allowRoot; msg is the reply to give when it did not resolve.
func foRef(tree code.Tree, ref string, allowRoot bool) (id string, msg string) {
	if isRootWord(ref) {
		if allowRoot {
			return "", ""
		}
		return "", "این‌جا باید یک پوشه بدهید، نه root."
	}
	id, ok, amb := tree.Resolve(ref)
	switch {
	case amb:
		return "", "چند پوشه با این عنوان هست؛ شناسه یا مسیر (پدر/فرزند) بدهید (/folder ls)."
	case !ok:
		return "", "پوشه‌ای با این نام یا شناسه پیدا نشد (/folder ls)."
	}
	return id, ""
}

func foPathText(tree code.Tree, id string) string {
	var parts []string
	for _, f := range tree.Path(id) {
		parts = append(parts, f.Title)
	}
	return html.EscapeString(strings.Join(parts, " / "))
}

func (b *Bot) foError(err error) string {
	switch {
	case errors.Is(err, store.ErrFolderNotEmpty):
		return "پوشه خالی نیست. با «parent» محتوا یک سطح بالا می‌رود، با «cascade» زیرپوشه‌ها هم حذف می‌شوند (کدها هرگز حذف نمی‌شوند)."
	case errors.Is(err, store.ErrNotFound):
		return "پوشه یا کد پیدا نشد."
	case errors.Is(err, store.ErrInvalid):
		return foFa(html.EscapeString(strings.TrimSuffix(err.Error(), ": invalid")))
	}
	b.log.Error("folder change", "err", err)
	return msgTryLater
}

// foFa gives the fixed English rule sentences a Persian form for the bot.
func foFa(s string) string {
	for en, fa := range map[string]string{
		"the folder needs a name":                           "پوشه باید نام داشته باشد.",
		"a folder cannot be inside itself":                  "پوشه را نمی‌شود داخل خودش گذاشت.",
		"a folder cannot be moved inside its own subfolder": "پوشه را نمی‌شود داخل زیرپوشه‌ی خودش برد.",
		"folders can be at most 5 levels deep":              "پوشه‌ها حداکثر 5 سطح تو در تو می‌شوند.",
		"the destination folder does not exist":             "پوشه‌ی مقصد وجود ندارد.",
		"the parent folder does not exist":                  "پوشه‌ی پدر وجود ندارد.",
	} {
		if s == en {
			return fa
		}
	}
	return s
}

func (b *Bot) foLs(ctx context.Context, fs folderAdminStore, args []string) string {
	v, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return msg
	}
	counts := map[string]int{}
	for _, r := range v.Folders {
		counts[r.ID] = r.Codes
	}
	var sb strings.Builder
	if len(args) > 0 {
		id, m := foRef(tree, strings.Join(args, " "), true)
		if m != "" {
			return m
		}
		if id != "" {
			fmt.Fprintf(&sb, "<b>%s</b> <code>%s</code>\n", foPathText(tree, id), id)
			for _, ch := range tree.Children(id) {
				f, _ := tree.Get(ch)
				fmt.Fprintf(&sb, "📁 %s <code>%s</code> — %d کد\n", html.EscapeString(f.Title), f.ID, counts[f.ID])
			}
		} else {
			sb.WriteString("<b>بدون پوشه</b>\n")
		}
		codes, err := fs.FolderCodes(ctx, id)
		if err != nil {
			return b.foError(err)
		}
		for _, c := range codes {
			fmt.Fprintf(&sb, "• <code>%s</code> — %s (%d فایل)\n", html.EscapeString(string(c.Slug)), html.EscapeString(c.Title), c.Items)
		}
		if len(codes) == 0 && (id == "" || len(tree.Children(id)) == 0) {
			sb.WriteString("خالی است.\n")
		}
		return sb.String()
	}
	if len(v.Folders) == 0 {
		return "هنوز پوشه‌ای نیست. با /folder new root «عنوان» بسازید."
	}
	fmt.Fprintf(&sb, "<b>پوشه‌ها (%d)</b>\n", len(v.Folders))
	for _, ff := range tree.Flatten() {
		indent := strings.Repeat("  ", ff.Depth-1)
		fmt.Fprintf(&sb, "%s📁 %s <code>%s</code> — %d کد\n", indent, html.EscapeString(ff.Title), ff.ID, counts[ff.ID])
	}
	fmt.Fprintf(&sb, "\nکدهای بدون پوشه: %d", v.RootCodes)
	return sb.String()
}

func (b *Bot) foNew(ctx context.Context, fs folderAdminStore, args []string) string {
	if len(args) < 2 {
		return "استفاده: /folder new " + html.EscapeString("«پدر|root» «عنوان»")
	}
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return msg
	}
	parent, m := foRef(tree, args[0], true)
	if m != "" {
		return m
	}
	f, err := fs.CreateFolder(ctx, strings.Join(args[1:], " "), parent)
	if err != nil {
		return b.foError(err)
	}
	return fmt.Sprintf("پوشه ساخته شد: %s — شناسه <code>%s</code>", html.EscapeString(f.Title), f.ID)
}

func (b *Bot) foRename(ctx context.Context, fs folderAdminStore, args []string) string {
	if len(args) < 2 {
		return "استفاده: /folder rename " + html.EscapeString("«پوشه» «عنوان»")
	}
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return msg
	}
	id, m := foRef(tree, args[0], false)
	if m != "" {
		return m
	}
	f, err := fs.RenameFolder(ctx, id, strings.Join(args[1:], " "))
	if err != nil {
		return b.foError(err)
	}
	return "نام پوشه شد: " + html.EscapeString(f.Title)
}

func (b *Bot) foMv(ctx context.Context, fs folderAdminStore, args []string) string {
	if len(args) != 2 {
		return "استفاده: /folder mv " + html.EscapeString("«پوشه» «پدر|root»")
	}
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return msg
	}
	id, m := foRef(tree, args[0], false)
	if m != "" {
		return m
	}
	parent, m := foRef(tree, args[1], true)
	if m != "" {
		return m
	}
	if _, err := fs.MoveFolder(ctx, id, parent); err != nil {
		return b.foError(err)
	}
	return "پوشه جابه‌جا شد."
}

func (b *Bot) foOrder(ctx context.Context, fs folderAdminStore, args []string) string {
	if len(args) != 2 {
		return "استفاده: /folder order " + html.EscapeString("«پوشه» «جایگاه»")
	}
	pos, err := strconv.Atoi(args[1])
	if err != nil {
		return "جایگاه باید عدد باشد (1 = اول)."
	}
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return msg
	}
	id, m := foRef(tree, args[0], false)
	if m != "" {
		return m
	}
	if err := fs.PlaceFolder(ctx, id, pos); err != nil {
		return b.foError(err)
	}
	return "ترتیب پوشه‌ها عوض شد."
}

func (b *Bot) foMoveCodes(ctx context.Context, fs folderAdminStore, args []string) string {
	if len(args) < 2 {
		return "استفاده: /folder move " + html.EscapeString("«کد» [«کد»...] «پوشه|root»")
	}
	_, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return msg
	}
	dest, m := foRef(tree, args[len(args)-1], true)
	if m != "" {
		return m
	}
	var ids []code.ID
	for _, raw := range args[:len(args)-1] {
		slug, err := code.ParseSlug(raw)
		if err != nil {
			return msgBadCode
		}
		c, err := b.store.CodeBySlug(ctx, slug)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return msgNoSuchCode
			}
			return b.foError(err)
		}
		ids = append(ids, c.ID)
	}
	n, err := fs.MoveCodes(ctx, ids, dest)
	if err != nil {
		return b.foError(err)
	}
	if dest == "" {
		return countFa(n, "کد") + " از پوشه بیرون آمد."
	}
	return countFa(n, "کد") + " به «" + foPathText(tree, dest) + "» رفت."
}

// ── delete, with a confirmation ────────────────────────────────────────────

func (b *Bot) foAskRemove(ctx context.Context, fs folderAdminStore, chat int64, args []string) string {
	if len(args) < 1 || len(args) > 2 {
		return "استفاده: /folder rm " + html.EscapeString("«پوشه» [parent|cascade]")
	}
	mode := code.DeleteForbid
	if len(args) == 2 {
		m, err := code.ParseDeleteMode(args[1])
		if err != nil {
			return "حالت حذف: parent یا cascade (یا خالی)."
		}
		mode = m
	}
	v, tree, msg := b.foTree(ctx, fs)
	if msg != "" {
		return msg
	}
	id, m := foRef(tree, args[0], false)
	if m != "" {
		return m
	}
	codes := 0
	for _, r := range v.Folders {
		if r.ID == id {
			codes = r.Codes
		}
	}
	subs := len(tree.Subtree(id)) - 1
	if mode == code.DeleteForbid && (subs > 0 || codes > 0) {
		return fmt.Sprintf("«%s» خالی نیست (%d زیرپوشه، %d کد). برای حذف با محتوا یکی را بزنید:\n/folder rm %s parent — محتوا یک سطح بالا می‌رود\n/folder rm %s cascade — زیرپوشه‌ها هم حذف می‌شوند، کدها یک سطح بالا می‌روند",
			foPathText(tree, id), subs, codes, id, id)
	}
	text := fmt.Sprintf("پوشه‌ی «%s» حذف شود؟", foPathText(tree, id))
	switch mode {
	case code.DeleteToParent:
		text += "\nزیرپوشه‌ها و کدهای آن یک سطح بالا می‌روند."
	case code.DeleteCascade:
		text += fmt.Sprintf("\n%d زیرپوشه هم حذف می‌شود؛ کدها حذف نمی‌شوند و یک سطح بالا می‌روند.", subs)
	}
	b.Render(ctx, chat, 0, ui.ConfirmDanger("🗑", "حذف پوشه", text, "", "🗑 بله، حذف شود", "fd:y:"+string(mode)+":"+id, "fd:n"))
	return ""
}

func fdCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	parts := strings.Split(c.Arg, ":")
	switch parts[0] {
	case "n":
		b.Render(ctx, c.Chat, c.MessageID, cancelledScreen())
		return CallbackAnswer{}
	case "y":
	default:
		return fdMenu(ctx, b, c, parts) // the buttons of the folder screens (menu_folders.go)
	}
	fs, ok := b.folderAdmin()
	if !ok {
		return CallbackAnswer{Text: plainText(msgFolderUnavailable), Alert: true}
	}
	parts = strings.SplitN(c.Arg, ":", 3) // y, mode, id
	if len(parts) != 3 {
		return CallbackAnswer{}
	}
	mode, err := code.ParseDeleteMode(parts[1])
	if err != nil {
		return CallbackAnswer{}
	}
	res, err := fs.DeleteFolder(ctx, parts[2], mode)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			b.Render(ctx, c.Chat, c.MessageID, noteScreen("⚠️", "پوشه پیدا نشد", "این پوشه دیگر وجود ندارد؛ شاید حذف شده.", []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")}))
			return CallbackAnswer{}
		}
		b.Render(ctx, c.Chat, c.MessageID, noteScreen("⚠️", "پوشه حذف نشد", b.foError(err), []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")}))
		return CallbackAnswer{}
	}
	line := "پوشه حذف شد."
	if res.MovedCodes+res.MovedFolders > 0 {
		line = fmt.Sprintf("پوشه حذف شد. %s و %s یک سطح بالا رفتند.", countFa(res.MovedCodes, "کد"), countFa(res.MovedFolders, "زیرپوشه"))
	}
	b.Render(ctx, c.Chat, c.MessageID, noteScreen("✅", "پوشه حذف شد", line, []ui.Btn{ui.Cb("📁 پوشه‌ها", "fd:l:-:0")}))
	return CallbackAnswer{Text: "🗑 پوشه حذف شد"}
}
