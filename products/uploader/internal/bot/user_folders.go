package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Folders, the user side (Lane F). /folders opens the browser; the buttons are
// "fo:o:<folder|->:<page>" (open) and "fo:c:<code id>" (get a code).
//
// UP-04: the person browsing has passed no gate, so the store lists only codes
// that ask nothing of them, and a folder that holds only gated codes is
// reported as missing (store.BrowseFolder). On top of that, while a mandatory
// library lock is on every code is gated, so nothing is listed at all, the same
// rule inline search follows (libraryGatesEverything). Pressing "get" runs the
// normal redeem, so every gate is still checked there.

type folderBrowseStore interface {
	BrowseFolder(ctx context.Context, folder string, page, size int) (store.Browse, error)
}

const browsePage = 10

func init() {
	RegisterCommand("folders", Command{Public: true, Run: cmdFolders})
	RegisterCallback("fo:", Callback{Run: foCallback})
}

func cmdFolders(ctx context.Context, b *Bot, c CmdContext) string {
	b.foShow(ctx, c.Chat, 0, "", 0)
	return ""
}

func foCallback(ctx context.Context, b *Bot, c CallbackCtx) CallbackAnswer {
	switch {
	case strings.HasPrefix(c.Arg, "o:"):
		parts := strings.Split(c.Arg[2:], ":")
		folder := parts[0]
		if folder == "-" {
			folder = ""
		}
		page := 0
		if len(parts) > 1 {
			page, _ = strconv.Atoi(parts[1])
		}
		b.foShow(ctx, c.Chat, c.MessageID, folder, page)
	case strings.HasPrefix(c.Arg, "c:"):
		if b.libraryGatesEverything(ctx) {
			return b.toast(ctx, "folder.empty")
		}
		cd, err := b.store.Code(ctx, code.ID(c.Arg[2:]))
		if err != nil {
			return b.toast(ctx, "text.not_found")
		}
		b.redeem(ctx, c.Chat, c.User, string(cd.Slug), 0)
	}
	return CallbackAnswer{}
}

// foShow draws one folder for a user: editMessage != 0 edits in place.
func (b *Bot) foShow(ctx context.Context, chat, editMessage int64, folder string, page int) {
	bs, ok := storeAs[folderBrowseStore](b)
	if !ok {
		b.sayKey(ctx, chat, editMessage, "folder.unavailable", nil)
		return
	}
	if b.libraryGatesEverything(ctx) {
		b.sayKey(ctx, chat, editMessage, "folder.empty", nil)
		return
	}
	v, err := bs.BrowseFolder(ctx, folder, page, browsePage)
	if errors.Is(err, store.ErrNotFound) {
		// missing and "only gated content" look the same, on purpose
		b.sayKey(ctx, chat, editMessage, "folder.empty", b.foRootKeyboard(ctx))
		return
	}
	if err != nil {
		b.log.Warn("browse folder", "err", err)
		b.sayKey(ctx, chat, editMessage, texts.KeyTryLater, nil)
		return
	}
	kb := b.foBrowseKeyboard(ctx, v, page)
	switch {
	case v.Folder != nil:
		// A folder's path is the owner's own titles.
		b.reply(ctx, chat, editMessage, foBrowseText(v), kb)
	case len(v.Children) == 0 && len(v.Codes) == 0:
		b.sayKey(ctx, chat, editMessage, "folder.empty", kb)
	default:
		b.sayKey(ctx, chat, editMessage, "folder.root", kb)
	}
}

func (b *Bot) foRootKeyboard(ctx context.Context) *tg.InlineKeyboardMarkup {
	return rowsKB([]ui.Btn{ui.Cb(b.label(ctx, "btn.folders"), "fo:o:-:0")}, b.userHomeRow(ctx))
}

func foBrowseText(v store.Browse) string {
	var parts []string
	for _, f := range v.Path {
		parts = append(parts, f.Title)
	}
	return ui.NewPage("📁", strings.Join(parts, " / ")).String()
}

// foBrowseKeyboard is S33: the folders and codes one to a row, the pager, and
// the way back (up one folder) with the home button last.
func (b *Bot) foBrowseKeyboard(ctx context.Context, v store.Browse, page int) *tg.InlineKeyboardMarkup {
	var rows [][]ui.Btn
	for _, ch := range v.Children {
		rows = append(rows, []ui.Btn{ui.Cb("📁 "+ch.Title, "fo:o:"+ch.ID+":0")})
	}
	for _, c := range v.Codes {
		if data := "fo:c:" + string(c.ID); len(data) <= 64 {
			rows = append(rows, []ui.Btn{ui.Cb(c.Title, data)})
		}
	}
	id := "-"
	if v.Folder != nil {
		id = v.Folder.ID
	}
	total := ui.Pages(v.Total, browsePage)
	if pager := ui.Pager(page, total, "fo:o:"+id+":"); len(pager) > 0 {
		rows = append(rows, pager)
	}
	last := b.userHomeRow(ctx)
	if v.Folder != nil {
		up := "-"
		if v.Folder.ParentID != "" {
			up = v.Folder.ParentID
		}
		last = []ui.Btn{ui.Cb(b.label(ctx, "btn.back"), "fo:o:"+up+":0"), ui.Cb(b.label(ctx, "btn.home"), "u:m")}
	}
	rows = append(rows, last)
	return rowsKB(rows...)
}
