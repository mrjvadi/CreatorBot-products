package uitest_test

import (
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
)

func kb(rows ...[]tg.InlineKeyboardButton) *tg.InlineKeyboardMarkup {
	return &tg.InlineKeyboardMarkup{InlineKeyboard: rows}
}
func cb(text, data string) tg.InlineKeyboardButton {
	return tg.InlineKeyboardButton{Text: text, CallbackData: data}
}

func TestCheckScreenAcceptsAGoodPage(t *testing.T) {
	text := "<b>🗂 کد</b>\n\nلینک: <code>https://t.me/b?start=x1</code>\nمالک: @mybot1 · TON\n\n<i>دکمه را بزنید.</i>"
	k := kb(
		[]tg.InlineKeyboardButton{{Text: "📋 کپی لینک", CopyText: &tg.CopyTextButton{Text: "https://t.me/b?start=x1"}, Style: "primary"}, cb("📊 آمار کد", "c:st:c1")},
		[]tg.InlineKeyboardButton{cb("خاموش", "x:y"), cb("1 دقیقه ✓", "x:y"), cb("5 دقیقه", "x:y")},
		[]tg.InlineKeyboardButton{cb("↩️ بازگشت", "c:l:all:0"), cb("🏠 منوی اصلی", "a:h")},
	)
	if p := uitest.CheckScreen(text, k, uitest.Opts{}); len(p) != 0 {
		t.Errorf("%v", p)
	}
}

func TestCheckScreenFindsEveryRuleBreak(t *testing.T) {
	big := strings.Repeat("a:", 40)
	cases := []struct {
		name string
		text string
		kb   *tg.InlineKeyboardMarkup
		opts uitest.Opts
		want string
	}{
		{"bad html", "<b>🗂 x</b> a < b", kb(), uitest.Opts{}, "invalid Telegram HTML"},
		{"no title", "سلام", kb([]tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "no <b>icon title"},
		{"no icon", "<b>کد</b>", kb([]tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "no icon"},
		{"icon not in table", "<b>🦄 کد</b>", kb([]tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "not in the icon table"},
		{"latin word", "<b>🗂 x</b>\nhello", kb([]tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, `Latin word "hello"`},
		{"persian digit", "<b>🗂 x</b>\n۵ کد", kb([]tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "Persian digit"},
		{"latin in button", "<b>🗂 x</b>", kb([]tg.InlineKeyboardButton{cb("🏠 menu", "a:h")}), uitest.Opts{}, "Latin word"},
		{"3 with icons", "<b>🗂 x</b>", kb([]tg.InlineKeyboardButton{cb("🗂 کدها", "a"), cb("📁 پوشه‌ها", "b"), cb("🔒 قفل‌ها", "c")}, []tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "has 3 buttons"},
		{"4 chips", "<b>🗂 x</b>", kb([]tg.InlineKeyboardButton{cb("1", "a"), cb("2", "a"), cb("3", "a"), cb("4", "a")}, []tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "has 4 buttons"},
		{"two coloured", "<b>🗂 x</b>", kb([]tg.InlineKeyboardButton{{Text: "➕ ب", CallbackData: "a", Style: "primary"}, {Text: "🗑 ج", CallbackData: "a", Style: "danger"}}, []tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "2 coloured"},
		{"no nav", "<b>🗂 x</b>", kb([]tg.InlineKeyboardButton{cb("➕ ب", "a")}), uitest.Opts{}, "not navigation"},
		{"long data", "<b>🗂 x</b>", kb([]tg.InlineKeyboardButton{cb("🏠 منوی اصلی", big)}), uitest.Opts{}, "over 64"},
		{"copy not in code", "<b>🗂 x</b>\nلینک", kb([]tg.InlineKeyboardButton{{Text: "📋 کپی", CopyText: &tg.CopyTextButton{Text: "v"}}}, []tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "no <code>"},
		{"two icons", "<b>🗂 x</b>", kb([]tg.InlineKeyboardButton{cb("🗂🔒 ب", "a")}, []tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "not in the icon table"},
		{"too long", "<b>🗂 x</b>" + strings.Repeat("\nخط", 12), kb([]tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")}), uitest.Opts{}, "lines, over 12"},
	}
	for _, c := range cases {
		p := uitest.CheckScreen(c.text, c.kb, c.opts)
		if !strings.Contains(strings.Join(p, "\n"), c.want) {
			t.Errorf("%s: want %q, got %v", c.name, c.want, p)
		}
	}
	// the opts that relax rules
	if p := uitest.CheckScreen("<b>🏠 خانه</b>", kb([]tg.InlineKeyboardButton{cb("➕ ب", "a")}), uitest.Opts{NavExempt: true}); len(p) != 0 {
		t.Errorf("NavExempt: %v", p)
	}
	if p := uitest.CheckScreen("⚠️ خطا", kb([]tg.InlineKeyboardButton{cb("🗂 کدها", "a"), cb("↩️ بازگشت", "a")}), uitest.Opts{NoTitle: true}); len(p) != 0 {
		t.Errorf("NoTitle: %v", p)
	}
	if p := uitest.CheckScreen("<b>🗂 کد</b>\nVPN", nil, uitest.Opts{AllowLatin: []string{"VPN"}}); len(p) != 0 {
		t.Errorf("AllowLatin: %v", p)
	}
}

func TestIconTablesHaveNoDuplicates(t *testing.T) {
	seen := map[string]bool{}
	for _, g := range [][]string{uitest.SharedIcons, uitest.UploaderIcons, uitest.MarkIcons} {
		for _, i := range g {
			k := strings.ReplaceAll(i, "️", "")
			if seen[k] {
				t.Errorf("icon %q listed twice", i)
			}
			seen[k] = true
		}
	}
}

func TestParseInventory(t *testing.T) {
	md := "### 1.1 دستورها\n\n| دستور | کار |\n|---|---|\n| `/start` | x |\n| `/enable` `/disable کد` | x |\n| `/gl` پ `ls add` | x |\n| `/regtest_*` | x |\n| بدون دستور | x |\n\n### 1.2 callbackها\n\n| پیشوند | کار |\n|---|---|\n| `check:<slug>` | x |\n| `vu:` `vd:` | x |\n| `dc:y:<slug>` `dc:n` | x |\n\n### ۱.۳ حالت\n\n| `zz:` | x |\n"
	inv := uitest.ParseInventory(md)
	if got := strings.Join(inv.Commands, ","); got != "disable,enable,gl,start" {
		t.Errorf("commands = %s", got)
	}
	if got := strings.Join(inv.Prefixes, ","); got != "check:,dc:,vd:,vu:" {
		t.Errorf("prefixes = %s", got)
	}
}

func TestRenderDocUsesTheWalletFormat(t *testing.T) {
	out := uitest.RenderDoc([]uitest.Section{{Title: "نمونه", Shots: []uitest.Shot{
		{Text: "<b>🗂 x</b>", KB: kb([]tg.InlineKeyboardButton{{Text: "📋 کپی", CopyText: &tg.CopyTextButton{Text: "v"}, Style: "primary"}, {Text: "🌐 پنل", URL: "https://t.me/x"}}, []tg.InlineKeyboardButton{cb("🏠 منوی اصلی", "a:h")})},
		{Edit: true, Text: "y"},
	}}})
	for _, w := range []string{"# نمونه", "## 1. پیام جدید", "```\n<b>🗂 x</b>\n```", "- ردیف 1: `📋 کپی` [primary] {کپی: v} | `🌐 پنل` ↗ https://t.me/x", "- ردیف 2: `🏠 منوی اصلی` → a:h", "## 2. ویرایش پیام قبلی", "_بدون دکمه_"} {
		if !strings.Contains(out, w) {
			t.Errorf("missing %q in\n%s", w, out)
		}
	}
}
