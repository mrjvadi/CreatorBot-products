package bot

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"html"
	"strconv"
	"strings"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// S11 the files of a code (five to a page) and the actions on one file:
// caption (T03), up, down, delete with a question. Positions in callback data
// are the numbers people see (1-based).
//
//	c:f:<id>:<page>   c:fi:<id>:<n>   c:fu:<id>:<n>   c:fd:<id>:<n>
//	c:fr:<id>:<n>     c:fry:<id>:<n>:<token>   c:i:<id>:fc:<n>   c:s:<id>:fcx:<n>

const filesPerPage = 5

// itemToken is a short fingerprint of an item, carried by the delete button so
// a button made before the files were reordered cannot delete another file.
func itemToken(it code.Item) string {
	h := sha1.Sum([]byte(it.FileUniqueID + "|" + it.FileID))
	return hex.EncodeToString(h[:2])
}

func itemLine(n int, it code.Item) string {
	cap := "بدون کپشن"
	if t := strings.TrimSpace(it.Caption); t != "" {
		cap = "«" + html.EscapeString(shorten(t, 24)) + "»"
	}
	return strconv.Itoa(n) + ". " + kindIcon(it.Kind) + " " + kindName(it.Kind) + " · " + cap
}

func (b *Bot) filesScreen(cd code.Code, page int) ui.Screen {
	id := string(cd.ID)
	pages := ui.Pages(len(cd.Items), filesPerPage)
	page = ui.Clamp(page, pages)
	p := ui.NewPage("📎", "فایل‌های کد").Blank().Field("کد", ui.Code(string(cd.Slug)))
	p.Text(ui.PageOf(page, pages))
	p.Blank()
	from := page * filesPerPage
	to := min(from+filesPerPage, len(cd.Items))
	if len(cd.Items) == 0 {
		p.Text("این کد هنوز فایلی ندارد.")
	}
	var chips []ui.Btn
	for i := from; i < to; i++ {
		p.Line(itemLine(i+1, cd.Items[i]))
		chips = append(chips, ui.Cb(strconv.Itoa(i+1), ui.D("c", "fi", id, strconv.Itoa(i+1))))
	}
	s := ui.Screen{Text: p.String()}
	s.AddRows(ui.ChipRows(3, chips...)...)
	s.Add(ui.Pager(page, pages, "c:f:"+id+":")...)
	s.Add(ui.Primary("➕ افزودن فایل", ui.D("c", "ad", id)))
	s.Add(ui.Nav(ui.D("c", "o", id))...)
	return s
}

func (b *Bot) fileScreen(cd code.Code, n int) ui.Screen {
	id := string(cd.ID)
	it := cd.Items[n-1]
	p := ui.NewPage("📎", "فایل "+strconv.Itoa(n)).Blank().Field("کد", ui.Code(string(cd.Slug)))
	p.Text(kindIcon(it.Kind) + " " + kindName(it.Kind) + " · " + ui.Int(int64(n)) + " از " + ui.Int(int64(len(cd.Items))))
	if t := strings.TrimSpace(it.Caption); t != "" {
		p.Line("کپشن: «" + html.EscapeString(shorten(t, 120)) + "»")
	} else {
		p.Text("کپشن: ندارد")
	}
	var extras []string
	if it.CaptionAbove {
		extras = append(extras, "کپشن بالا")
	}
	if it.Cover.IsSet() {
		extras = append(extras, "کاور")
	}
	if len(it.CaptionEntities) > 0 {
		extras = append(extras, "قالب‌بندی کپشن")
	}
	if len(extras) > 0 {
		p.Text(strings.Join(extras, " · "))
	}
	s := p.Screen()
	s.Add(ui.Cb("✏️ کپشن", ui.D("c", "i", id, "fc", strconv.Itoa(n))), ui.Danger("🗑 حذف فایل", ui.D("c", "fr", id, strconv.Itoa(n))))
	var mv []ui.Btn
	if n > 1 {
		mv = append(mv, ui.Cb("⬆️ بالا", ui.D("c", "fu", id, strconv.Itoa(n))))
	}
	if n < len(cd.Items) {
		mv = append(mv, ui.Cb("⬇️ پایین", ui.D("c", "fd", id, strconv.Itoa(n))))
	}
	s.Add(mv...)
	page := (n - 1) / filesPerPage
	s.Add(ui.Nav(ui.D("c", "f", id, strconv.Itoa(page)))...)
	return s
}

func (b *Bot) codeFilesRoute(ctx context.Context, c CallbackCtx, verb string, args []string) CallbackAnswer {
	if len(args) == 0 {
		return CallbackAnswer{}
	}
	cd, ok := b.loadCodeByID(ctx, args[0])
	if !ok {
		b.Render(ctx, c.Chat, c.MessageID, codeGone())
		return CallbackAnswer{}
	}
	id := string(cd.ID)
	show := func(s ui.Screen) { b.Render(ctx, c.Chat, c.MessageID, s) }
	if verb == "f" {
		page := 0
		if len(args) > 1 {
			page, _ = strconv.Atoi(args[1])
		}
		show(b.filesScreen(cd, page))
		return CallbackAnswer{}
	}
	n := 0
	if len(args) > 1 {
		n, _ = strconv.Atoi(args[1])
	}
	if n < 1 || n > len(cd.Items) {
		// The files changed since this button was drawn.
		show(b.filesScreen(cd, 0))
		return CallbackAnswer{Text: "فهرست فایل‌ها عوض شده بود؛ تازه شد."}
	}
	switch verb {
	case "fi":
		show(b.fileScreen(cd, n))
	case "fu", "fd":
		ed, ok := b.editor()
		if !ok {
			return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
		}
		to := n - 2
		if verb == "fd" {
			to = n
		}
		if to < 0 || to >= len(cd.Items) {
			return CallbackAnswer{}
		}
		if err := ed.MoveItem(ctx, cd.ID, n-1, to); err != nil {
			return CallbackAnswer{Text: plainText(b.editFailed(err, "move item")), Alert: true}
		}
		cd.Items[n-1], cd.Items[to] = cd.Items[to], cd.Items[n-1]
		show(b.fileScreen(cd, to+1))
		return CallbackAnswer{Text: "فایل جابه‌جا شد"}
	case "fr":
		it := cd.Items[n-1]
		show(ui.ConfirmDanger("🗑", "حذف فایل",
			"فایل "+ui.Int(int64(n))+" ("+kindName(it.Kind)+") از کد "+ui.Code(string(cd.Slug))+" حذف می‌شود.",
			"این کار برگشت‌پذیر نیست.", "🗑 بله، حذف شود",
			ui.D("c", "fry", id, strconv.Itoa(n), itemToken(it)), ui.D("c", "fi", id, strconv.Itoa(n))))
	case "fry":
		if len(args) < 3 || args[2] != itemToken(cd.Items[n-1]) {
			show(b.filesScreen(cd, 0))
			return CallbackAnswer{Text: "فهرست فایل‌ها عوض شده بود؛ چیزی حذف نشد.", Alert: true}
		}
		ed, ok := b.editor()
		if !ok {
			return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
		}
		if err := ed.RemoveItem(ctx, cd.ID, n-1); err != nil {
			return CallbackAnswer{Text: plainText(b.editFailed(err, "remove item")), Alert: true}
		}
		cd.Items = append(append([]code.Item(nil), cd.Items[:n-1]...), cd.Items[n:]...)
		show(b.filesScreen(cd, (n-1)/filesPerPage))
		return CallbackAnswer{Text: "🗑 فایل حذف شد"}
	}
	return CallbackAnswer{}
}

// ── T03 the caption of one file ────────────────────────────────────────────

func askFileCaption(ctx context.Context, b *Bot, c CallbackCtx, cd code.Code, n string) {
	b.AskInput(ctx, inFileCaption, c.Chat, c.User, c.MessageID, ui.D("c", "fi", string(cd.ID), n), map[string]string{"id": string(cd.ID), "n": n})
}

var inFileCaption = RegisterInput("file_caption", InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(d map[string]string) ui.Screen {
		s := ui.PromptIcon("✏️", "کپشن فایل", "کپشنِ این فایل را بنویسید. برای پاک‌کردن، «حذف» را بزنید.", "لوگوی نسخهٔ 2", ui.InputCancel)
		s.Rows = append([][]ui.Btn{{ui.Cb("🗑 حذف کپشن", ui.D("c", "s", d["id"], "fcx", d["n"]))}}, s.Rows...)
		return s
	},
	Handle: func(ctx context.Context, b *Bot, in InputCtx) InputResult {
		ctx = store.WithActor(ctx, in.User, "typed input") // so the change is in the audit log
		cd, ok := b.loadCodeByID(ctx, in.Data["id"])
		if !ok {
			s := codeGone()
			return InputResult{Done: &s}
		}
		n, _ := strconv.Atoi(in.Data["n"])
		if n < 1 || n > len(cd.Items) {
			s := b.filesScreen(cd, 0)
			return InputResult{Done: &s}
		}
		text := strings.TrimSpace(in.Text)
		if text == "" {
			return InputResult{Err: "کپشن نمی‌تواند خالی باشد؛ برای پاک‌کردن «حذف» را بزنید."}
		}
		if text == "حذف" {
			text = ""
		}
		if len([]rune(text)) > 1024 {
			return InputResult{Err: "کپشن تا 1,024 نویسه است."}
		}
		ed, ok := b.editor()
		if !ok {
			s := unavailableScreen()
			return InputResult{Done: &s}
		}
		if err := ed.SetItemCaption(ctx, cd.ID, n-1, text); err != nil {
			if errors.Is(err, store.ErrInvalid) {
				return InputResult{Err: html.EscapeString(invalidInFa(err))}
			}
			b.log.Error("set caption", "err", err)
			return InputResult{Err: html.EscapeString(plainText(msgTryLater))}
		}
		if cd, ok = b.loadCodeByID(ctx, in.Data["id"]); !ok {
			s := codeGone()
			return InputResult{Done: &s}
		}
		s := b.fileScreen(cd, n)
		return InputResult{Done: &s}
	},
})

// clearFileCaption is the «🗑 حذف کپشن» button of the prompt.
func (b *Bot) clearFileCaption(ctx context.Context, c CallbackCtx, cd code.Code, nStr string) CallbackAnswer {
	n, _ := strconv.Atoi(nStr)
	if n < 1 || n > len(cd.Items) {
		return CallbackAnswer{}
	}
	ed, ok := b.editor()
	if !ok {
		return CallbackAnswer{Text: msgAuthoringUnavailable, Alert: true}
	}
	if err := ed.SetItemCaption(ctx, cd.ID, n-1, ""); err != nil {
		return CallbackAnswer{Text: plainText(b.editFailed(err, "clear caption")), Alert: true}
	}
	b.clearPending(ctx, c.User)
	cd.Items[n-1].Caption = ""
	cd.Items[n-1].CaptionEntities = nil
	b.Render(ctx, c.Chat, c.MessageID, b.fileScreen(cd, n))
	return CallbackAnswer{Text: "🗑 کپشن پاک شد"}
}
