package ui_test

import (
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
)

func TestDataCodecKeepsEveryButtonWithin64Bytes(t *testing.T) {
	// the longest real code id: "c"+17 digits (old rows); new ones are "c"+16 hex
	id := "c" + strings.Repeat("9", 17)
	for _, c := range []struct {
		d, v string
		a    []string
	}{
		{"c", "s", []string{id, "ad", "1440"}},
		{"c", "xy", []string{id}},
		{"fd", "l", []string{"-", "0"}},
		{"a", "h", nil},
	} {
		got, err := ui.Data(c.d, c.v, c.a...)
		if err != nil || len(got) > ui.MaxData {
			t.Errorf("%v: %q %v", c, got, err)
		}
	}
	if got := ui.D("c", "s", id, "ad", "1440"); got != "c:s:"+id+":ad:1440" {
		t.Errorf("got %q", got)
	}
	// a 64-char slug can never be an argument
	slug := strings.Repeat("a", 64)
	if _, err := ui.Data("c", "o", slug); err == nil {
		t.Error("a 64-char argument was accepted")
	}
	// three max-size args overflow the total
	a := strings.Repeat("x", ui.MaxArg)
	if _, err := ui.Data("c", "s", a, a, a); err == nil {
		t.Error("over 64 bytes was accepted")
	}
	for _, bad := range []string{"a:b", "", "x y", "é", "a/b"} {
		if _, err := ui.Data("c", "o", bad); err == nil {
			t.Errorf("argument %q accepted", bad)
		}
	}
	for _, c := range []struct{ d, v string }{{"", "o"}, {"C", "o"}, {"c", ""}, {"c", "toolong"}, {"c:", "o"}} {
		if _, err := ui.Data(c.d, c.v); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("D must panic on a bad value")
		}
	}()
	ui.D("c", "o", slug)
}

func TestParse(t *testing.T) {
	p, ok := ui.Parse("c:s:c123:ad:5")
	if !ok || p.Domain != "c" || p.Verb != "s" || p.Arg(0) != "c123" || p.Arg(2) != "5" || p.Arg(3) != "" {
		t.Errorf("%+v %v", p, ok)
	}
	if _, ok := ui.Parse("noop"); ok {
		t.Error("noop has no verb")
	}
	if p, ok := ui.Parse("dc:y:summer-pack"); !ok || p.Domain != "dc" || p.Arg(0) != "summer-pack" {
		t.Errorf("old buttons must still parse: %+v", p)
	}
	if !ui.ValidArg("c0123456789abcdef") || ui.ValidArg("a:b") || ui.ValidArg(strings.Repeat("a", 33)) {
		t.Error("ValidArg")
	}
}

func TestFormatters(t *testing.T) {
	now := time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC) // 17 آبان 1405
	if got := ui.Jalali(now); got != "17 آبان 1405" {
		t.Errorf("Jalali = %q", got)
	}
	if got := ui.Relative(now.Add(72*time.Hour), now); got != "3 روز دیگر" {
		t.Errorf("Relative = %q", got)
	}
	if got := ui.Int(1240); got != "1,240" {
		t.Errorf("Int = %q", got)
	}
	if got := ui.Money(150000, 0, "تومان"); got != "150,000 تومان" {
		t.Errorf("Money = %q", got)
	}
	for m, want := range map[int]string{0: "خاموش", 1: "1 دقیقه", 30: "30 دقیقه", 60: "1 ساعت", 90: "90 دقیقه", 1440: "1 روز", 2880: "2 روز", 1500: "25 ساعت"} {
		if got := ui.Minutes(m); got != want {
			t.Errorf("Minutes(%d) = %q, want %q", m, got, want)
		}
	}
	for h, want := range map[int]string{0: "بدون انقضا", 1: "1 ساعت", 24: "1 روز", 168: "7 روز", 30: "30 ساعت"} {
		if got := ui.Hours(h); got != want {
			t.Errorf("Hours(%d) = %q, want %q", h, got, want)
		}
	}
	if ui.PageOf(0, 4) != "صفحهٔ 1 از 4" || ui.Pages(0, 8) != 1 || ui.Pages(9, 8) != 2 || ui.Clamp(9, 3) != 2 || ui.Clamp(-1, 3) != 0 {
		t.Error("paging maths")
	}
}

func TestPageIsInTheGuideShape(t *testing.T) {
	p := ui.NewPage("🗂", "کد summer-pack").
		Text("فعال").
		Field("دریافت", "24 بار").
		FieldText("عنوان", "a<b>").
		Field("لینک", ui.Code("https://t.me/b?start=x1")).
		Hint("برای تغییر هر مورد دکمه‌اش را بزنید.")
	want := "<b>🗂 کد summer-pack</b>\n\nفعال\nدریافت: 24 بار\nعنوان: a&lt;b&gt;\nلینک: <code>https://t.me/b?start=x1</code>\n\n<i>برای تغییر هر مورد دکمه‌اش را بزنید.</i>"
	if got := p.String(); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if m := uitest.ValidateHTML(p.String()); m != "" {
		t.Error(m)
	}
	// Blank never doubles or leads
	q := ui.NewPage("🏠", "x").Blank().Blank().Text("a").Blank().Blank()
	if q.String() != "<b>🏠 x</b>\n\na" {
		t.Errorf("%q", q.String())
	}
}

func TestKeyboardHelpers(t *testing.T) {
	nav := ui.Nav("c:l:all:0")
	if len(nav) != 2 || nav[0].Text != "↩️ بازگشت" || nav[0].Data != "c:l:all:0" || nav[1].Text != "🏠 منوی اصلی" || nav[1].Data != ui.HomeData {
		t.Errorf("%+v", nav)
	}
	if n := ui.Nav(""); len(n) != 1 || n[0].Data != ui.HomeData {
		t.Errorf("%+v", n)
	}
	if b := ui.Toggle("🛡", "محافظت", true, "c:t:x:pr"); b.Text != "🛡 محافظت: روشن" {
		t.Error(b.Text)
	}
	if b := ui.Toggle("🛡", "محافظت", false, "c:t:x:pr"); b.Text != "🛡 محافظت: خاموش" {
		t.Error(b.Text)
	}
	if b := ui.Value("🔢", "سقف", "50 دریافت", "d"); b.Text != "🔢 سقف: 50 دریافت" {
		t.Error(b.Text)
	}
	if b := ui.Chip("1 دقیقه", true, "d"); b.Text != "1 دقیقه ✓" {
		t.Error(b.Text)
	}

	// pager: edges show one arrow, a single page shows none
	if r := ui.Pager(0, 4, "c:l:all:"); len(r) != 1 || r[0].Text != "بعدی ▶" || r[0].Data != "c:l:all:1" {
		t.Errorf("%+v", r)
	}
	if r := ui.Pager(2, 4, "c:l:all:"); len(r) != 2 || r[0].Data != "c:l:all:1" || r[1].Data != "c:l:all:3" {
		t.Errorf("%+v", r)
	}
	if r := ui.Pager(3, 4, "c:l:all:"); len(r) != 1 || r[0].Text != "◀ قبلی" {
		t.Errorf("%+v", r)
	}
	if ui.Pager(0, 1, "x:") != nil || ui.Pager(0, 0, "x:") != nil {
		t.Error("nothing to page")
	}

	rows := ui.NumberChips(8, func(i int) string { return ui.D("c", "o", "c"+string(rune('a'+i))) })
	if len(rows) != 3 || len(rows[0]) != 3 || len(rows[2]) != 2 || rows[0][0].Text != "1" || rows[2][1].Text != "8" {
		t.Errorf("%+v", rows)
	}
	if got := ui.ChipRows(9, ui.Cb("a", "x"), ui.Cb("b", "x"), ui.Cb("c", "x"), ui.Cb("d", "x")); len(got) != 2 || len(got[0]) != 3 {
		t.Errorf("perRow is clamped to 3: %+v", got)
	}
}

func TestConfirmPromptAndNote(t *testing.T) {
	c := ui.ConfirmDanger("🗑", "حذف کد", "کد "+ui.Code("summer-pack")+" پاک می‌شود.", "این کار برگشت‌پذیر نیست.", "🗑 بله، حذف شود", "c:xy:c1", "c:o:c1")
	if len(c.Rows) != 1 || len(c.Rows[0]) != 2 || c.Rows[0][0].Style != ui.StyleDanger || c.Rows[0][1].Text != "انصراف" || c.Rows[0][1].Data != "c:o:c1" {
		t.Errorf("%+v", c.Rows)
	}
	if p := uitest.CheckScreen(c.Text, c.Markup(), uitest.Opts{}); len(p) != 0 {
		t.Errorf("%v\n%s", p, c.Text)
	}
	ok := ui.ConfirmSuccess("📣", "آمادهٔ ارسال", "برای 12 کاربر.", "", "✅ ارسال برای همه", "bc:go:3", "bc:no:3")
	if ok.Rows[0][0].Style != ui.StyleSuccess {
		t.Error("success confirm must be green")
	}

	pr := ui.Prompt("عنوان", "عنوانِ کد را بنویسید.", "بستهٔ تابستان", "")
	if pr.Rows[0][0].Text != "↩️ لغو" || pr.Rows[0][0].Data != ui.InputCancel {
		t.Errorf("%+v", pr.Rows)
	}
	if !strings.Contains(pr.Text, "مثال: <code>بستهٔ تابستان</code>") || !strings.HasPrefix(pr.Text, "<b>✏️ عنوان</b>") {
		t.Error(pr.Text)
	}
	if p := uitest.CheckScreen(pr.Text, pr.Markup(), uitest.Opts{}); len(p) != 0 {
		t.Errorf("%v", p)
	}
	n := pr.WithNote("عنوان نمی‌تواند خالی باشد.")
	if !strings.HasPrefix(n.Text, "<b>✏️ عنوان</b>\n\n⚠️ عنوان نمی‌تواند خالی باشد.\n\n") || !strings.Contains(n.Text, "مثال:") {
		t.Error(n.Text)
	}
	if uitest.ValidateHTML(n.Text) != "" {
		t.Error(n.Text)
	}
}

func TestMarkupUsesBotkitStylesCopyAndLinks(t *testing.T) {
	var s ui.Screen
	s.Add(ui.CopyBtn("📋 کپی لینک", "https://t.me/b?start=x").Styled(ui.StylePrimary), ui.Link("📤 اشتراک‌گذاری", "https://t.me/share/url?url=x"))
	s.Add(ui.Cb("🗂 کدها", "c:l:all:0"), ui.Danger("🗑 حذف", "c:x:c1"))
	s.Add() // empty rows vanish
	kb := s.Markup()
	if len(kb.InlineKeyboard) != 2 {
		t.Fatalf("%d rows", len(kb.InlineKeyboard))
	}
	a, b := kb.InlineKeyboard[0][0], kb.InlineKeyboard[0][1]
	if a.CopyText == nil || a.CopyText.Text != "https://t.me/b?start=x" || a.Style != "primary" || b.URL == "" {
		t.Errorf("%+v %+v", a, b)
	}
	if d := kb.InlineKeyboard[1][1]; d.Style != "danger" || d.CallbackData != "c:x:c1" {
		t.Errorf("%+v", d)
	}
	// an over-long copy value degrades to botkit's noop button instead of failing
	long := ui.Screen{Rows: [][]ui.Btn{{ui.CopyBtn("📋 کپی", strings.Repeat("x", 300))}}}.Markup()
	if long.InlineKeyboard[0][0].CallbackData != "noop" {
		t.Errorf("%+v", long.InlineKeyboard[0][0])
	}
	if (ui.Screen{Text: "x"}).Markup() != nil {
		t.Error("no rows, no markup")
	}
}
