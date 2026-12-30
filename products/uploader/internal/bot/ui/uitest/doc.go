package uitest

import (
	"fmt"
	"strings"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

// Shot is one message the bot sent while a flow ran.
type Shot struct {
	Edit bool
	Chat int64
	Text string
	KB   *tg.InlineKeyboardMarkup
}

// Section is the screens of one flow (or one work package's flows).
type Section struct {
	Title string
	Shots []Shot
}

// DocHeader opens docs/bot-screens.md (the format of wallet/docs/bot-screens.md).
const DocHeader = "# صفحه‌های ربات آپلودر (خروجی خودکار)\n\n" +
	"تولیدشده توسط `TestWriteScreensDoc` از اجرای واقعی همهٔ جریان‌ها روی Bot API جعلی. دستی ویرایش نکنید.\n" +
	"قالب: متن پیام (HTML تلگرام)، سپس دکمه‌ها ردیف‌به‌ردیف؛ `[primary]`/`[success]`/`[danger]` رنگ دکمه است،\n" +
	"`{کپی: …}` دکمهٔ کپی، `→ داده` مقدار callback، `↗ لینک` دکمهٔ URL.\n\n"

// RenderDoc renders sections in the wallet's format.
func RenderDoc(sections []Section) string {
	var b strings.Builder
	b.WriteString(DocHeader)
	for _, s := range sections {
		fmt.Fprintf(&b, "# %s\n\n", s.Title)
		for i, sh := range s.Shots {
			kind := "پیام جدید"
			if sh.Edit {
				kind = "ویرایش پیام قبلی"
			}
			fmt.Fprintf(&b, "## %d. %s\n\n```\n%s\n```\n\n", i+1, kind, sh.Text)
			b.WriteString(FormatButtons(sh.KB))
		}
	}
	return b.String()
}

// FormatButtons writes the keyboard row by row: `text` [style] → data /
// {کپی: …} / ↗ url.
func FormatButtons(kb *tg.InlineKeyboardMarkup) string {
	if kb == nil || len(kb.InlineKeyboard) == 0 {
		return "_بدون دکمه_\n\n"
	}
	var b strings.Builder
	for i, row := range kb.InlineKeyboard {
		cells := make([]string, 0, len(row))
		for _, x := range row {
			c := "`" + x.Text + "`"
			if x.Style != "" {
				c += " [" + x.Style + "]"
			}
			switch {
			case x.CopyText != nil:
				c += " {کپی: " + x.CopyText.Text + "}"
			case x.URL != "":
				c += " ↗ " + x.URL
			case x.CallbackData != "":
				c += " → " + x.CallbackData
			}
			cells = append(cells, c)
		}
		fmt.Fprintf(&b, "- ردیف %d: %s\n", i+1, strings.Join(cells, " | "))
	}
	b.WriteString("\n")
	return b.String()
}
