package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
	"github.com/mrjvadi/products/uploader/internal/stars"
	"github.com/mrjvadi/products/uploader/internal/tgfiles"
)

// The real clients must keep satisfying the command-menu seam, or the admin
// menus silently stop being set (the bot finds them by interface).
var (
	_ bot.CommandScoper = (*tg.Client)(nil)
	_ bot.CommandScoper = stars.Telegram{}
)

// Package A (UX redesign): the shell, settings, admins, users, stats, backup.
// Every flow below is also a section of docs/bot-screens.md and goes through
// the shared HTML and shape checks.

const sectionA = "A پوسته و مدیریت"

func init() {
	RegisterFlow(Flow{Section: sectionA, Name: "خانه و راهنما", Opts: uitest.Opts{NavExempt: true}, Run: func(t *testing.T, h *Harness) {
		h.Say(owner, "/start")
		h.Say(owner, "/help")
		h.Press(owner, "a:help")
		h.Press(owner, "a:h")
		// an admin who may only read the numbers sees one section, not a wall of dead buttons
		must(t, h.st.SaveAdmin(context.Background(), admin.Admin{TelegramID: 2001, Perms: admin.Perms{ViewStats: true}}, owner))
		h.Say(2001, "/start")
	}})

	RegisterFlow(Flow{Section: sectionA, Name: "تنظیمات", Run: func(t *testing.T, h *Harness) {
		h.Press(owner, "se:h")
		h.Press(owner, "se:dl")
		h.Press(owner, "se:t:pr")
		h.Press(owner, "se:p:ad")
		h.Press(owner, "se:s:ad:30s")
		h.Press(owner, "se:i:ad")
		h.Say(owner, "172801") // too long: the same prompt, with the problem
		h.Say(owner, "45")
		h.Press(owner, "se:i:wt")
		h.Say(owner, "این فایل‌ها تا {time} دیگر پاک می‌شوند.")
		h.Press(owner, "se:wr")
		h.Press(owner, "se:sg")
		h.Press(owner, "se:i:sg")
		h.Say(owner, "ساخته‌شده با {code}")
		h.Press(owner, "se:sg:t")
		h.Press(owner, "se:sg:c")
		h.Press(owner, "se:st")
		must(t, h.st.SetStorageChat(context.Background(), -500))
		h.Press(owner, "se:st")
		h.Press(owner, "se:st:off")
		h.Press(owner, "se:st:offy")
		h.Press(owner, "se:up")
		h.Press(owner, "se:up:t")
		h.Press(owner, "se:i:cap")
		h.Say(owner, "7")
		h.Press(owner, "se:i:px")
		h.Say(owner, "ux_")
		h.Press(owner, "se:sp")
		h.Press(owner, "se:so:2")
		h.Press(owner, "se:i:of")
		h.Say(owner, "x")
		h.Press(owner, "in:c")
		h.Press(owner, "se:pv")
		h.Press(owner, "se:ps")
		h.Press(owner, "se:psy")
		h.Press(owner, "se:pr")
	}})

	RegisterFlow(Flow{Section: sectionA, Name: "ابزارهای انبوه", Run: func(t *testing.T, h *Harness) {
		h.build(t, "abc")
		h.Press(owner, "se:bk")
		h.Press(owner, "se:b:pr")
		h.Press(owner, "se:bg:pr:1")
		h.Say(owner, "nope") // a wrong phrase keeps the question
		h.Say(owner, "PROTECT 1")
		h.Press(owner, "se:b:ad")
		h.Press(owner, "se:bg:ad:30s")
		h.Press(owner, "in:c")
		h.Press(owner, "se:b:da")
	}})

	RegisterFlow(Flow{Section: sectionA, Name: "ادمین‌ها", Run: func(t *testing.T, h *Harness) {
		h.Press(owner, "ad:a")
		h.Press(owner, "ad:add")
		h.Say(owner, "ab")
		h.Say(owner, "555")
		h.Press(owner, "ad:ap:555:33")
		h.Press(owner, "ad:as:555:33")
		h.Press(owner, "ad:o:555")
		h.Press(owner, "ad:rm:555")
		h.Press(owner, "ad:ry:555")
		h.Press(owner, "ad:log")
	}})

	RegisterFlow(Flow{Section: sectionA, Name: "کاربران", Run: func(t *testing.T, h *Harness) {
		_, err := h.st.TouchUser(context.Background(), 701)
		must(t, err)
		h.Press(owner, "ad:u")
		h.Press(owner, "ad:pick")
		h.Say(owner, "12")     // too short, nobody's prefix: asked again
		h.Say(owner, "999999") // never used the bot: the confirm says so
		h.Press(owner, "ad:bny:999999")
		h.Press(owner, "ad:pick")
		h.Say(owner, "701")
		h.Press(owner, "ad:ban:701")
		h.Press(owner, "ad:bny:701")
		h.Press(owner, "ad:ls:b:0")
		h.Press(owner, "ad:unb:701")
		h.Press(owner, "ad:rd:701")
		h.Press(owner, "ad:rdy:701")
		h.Press(owner, "ad:msg:701")
		h.Say(owner, "سلام")
		h.Press(owner, "ad:ls:a:0")
		h.Press(owner, "ad:pick")
		h.Say(owner, "70") // an id prefix lists matches
	}})

	RegisterFlow(Flow{Section: sectionA, Name: "آمار و گزارش‌ها", Run: func(t *testing.T, h *Harness) {
		h.build(t, "abc")
		c := h.code(t, "abc")
		rep, _, err := h.st.AddReport(context.Background(), c, 42)
		must(t, err)
		id := itoa(rep.ID)
		h.Press(owner, "st:h")
		h.Press(owner, "st:top")
		h.Press(owner, "st:rp")
		h.Press(owner, "st:r:"+id)
		h.Press(owner, "st:rc:d:"+id)
	}})

	RegisterFlow(Flow{Section: sectionA, Name: "پشتیبان و پنل", Run: func(t *testing.T, h *Harness) {
		h.Press(owner, "bk:h")
		h.Press(owner, "bk:go") // this fake cannot send documents: a note, not silence
		h.Press(owner, "bk:rs")
		h.Say(owner, "/panel")
	}})

	RegisterFlow(Flow{Section: sectionA, Name: "میان‌برهای بدون آرگومان", Run: func(t *testing.T, h *Harness) {
		for _, c := range []string{"/stats", "/admins", "/admin", "/ban", "/unban", "/msg", "/resetdl", "/bulk", "/signature", "/storage",
			"/backup", "/preview", "/offer", "/slots", "/audit", "/reports", "/prefix", "/warn", "/defaults", "/removelinks"} {
			h.Say(owner, c)
		}
	}})
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fmtInt(n int64) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

// ── behaviour ──────────────────────────────────────────────────────────────

func lastIs(t *testing.T, r *rig, wantPrefix string) sent {
	t.Helper()
	l := r.tg.last()
	if !strings.HasPrefix(strings.TrimPrefix(l.text, "[edit] "), wantPrefix) {
		t.Fatalf("last message = %q, want it to start with %q", l.text, wantPrefix)
	}
	return l
}

func buttons(s sent) []string {
	var out []string
	if s.kb == nil {
		return out
	}
	for _, row := range s.kb.InlineKeyboard {
		for _, b := range row {
			out = append(out, b.CallbackData+"|"+b.URL)
		}
	}
	return out
}

func hasBtn(s sent, data string) bool {
	for _, b := range buttons(s) {
		if strings.HasPrefix(b, data+"|") {
			return true
		}
	}
	return false
}

func TestAdminStartShowsTheHomeWithLiveCounters(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.say(701, "hi")
	r.say(owner, "/start")
	l := lastIs(t, r, "<b>🏠 مدیریت ربات</b>")
	for _, want := range []string{"1 کد", "1 فایل", "2 کاربر"} { // owner and 701
		if !strings.Contains(l.text, want) {
			t.Errorf("home lacks %q:\n%s", want, l.text)
		}
	}
	for _, d := range []string{"n:go", "c:l:all:0", "fd:l:-:0", "gl:l", "bc:h", "pl:h", "st:h", "ad:u", "ad:a", "se:h", "bk:h", "a:help"} {
		if !hasBtn(l, d) {
			t.Errorf("home lacks the %s button: %v", d, buttons(l))
		}
	}
}

func TestHomeShowsOnlyWhatTheAdminMayUse(t *testing.T) {
	r := setup(t)
	must(t, r.st.SaveAdmin(context.Background(), admin.Admin{TelegramID: 2001, Perms: admin.Perms{ViewStats: true}}, owner))
	r.say(2001, "/start")
	l := r.tg.last()
	if !hasBtn(l, "st:h") || !hasBtn(l, "a:help") {
		t.Fatalf("a stats admin keeps the stats button and help: %v", buttons(l))
	}
	for _, d := range []string{"n:go", "c:l:all:0", "gl:l", "bc:h", "ad:u", "ad:a", "se:h", "bk:h", "pl:h"} {
		if hasBtn(l, d) {
			t.Errorf("a stats-only admin must not see %s", d)
		}
	}
	// a forged press on a section they do not have is ignored
	r.tg.reset()
	for _, d := range []string{"se:h", "ad:a", "ad:u", "bk:h", "se:b:da", "bk:go"} {
		r.press(2001, d)
	}
	if len(r.tg.out) != 0 {
		t.Fatalf("forged buttons rendered something: %+v", r.tg.out)
	}
}

func TestAStaleButtonTellsTheAdminAndShowsHome(t *testing.T) {
	r := setup(t)
	r.press(owner, "old:1:2")
	if a := r.tg.answers[len(r.tg.answers)-1]; a.text != ui.StaleToast || !a.alert {
		t.Fatalf("answer = %+v", a)
	}
	lastIs(t, r, "<b>🏠 مدیریت ربات</b>")
	// an ordinary user: silent, nothing sent
	r.tg.reset()
	r.press(user, "old:1:2")
	if a := r.tg.answers[len(r.tg.answers)-1]; a.text != "" || a.alert || len(r.tg.out) != 0 {
		t.Fatalf("a user must get a silent answer: %+v %+v", a, r.tg.out)
	}
}

func TestEveryNoArgShortcutOpensAScreenNotUsage(t *testing.T) {
	want := map[string]string{
		"/stats": "<b>📊 آمار</b>", "/admins": "<b>🛡 ادمین‌ها</b>", "/admin": "<b>🛡 ادمین‌ها</b>", "/ban": "<b>👥 کاربران</b>",
		"/unban": "<b>👥 کاربران</b>", "/msg": "<b>👥 کاربران</b>", "/resetdl": "<b>👥 کاربران</b>", "/bulk": "<b>🧰 ابزارهای انبوه</b>",
		"/signature": "<b>✍️ امضا</b>", "/storage": "<b>🗄 کانال ذخیره</b>", "/backup": "<b>💾 پشتیبان</b>", "/preview": "<b>👁 کانال‌های پیش‌نمایش</b>",
		"/offer": "<b>🧩", "/slots": "<b>🧩", "/audit": "<b>📜", "/reports": "<b>⚠️ گزارش‌ها</b>", "/prefix": "<b>📤 آپلودِ کاربران</b>",
		"/warn": "<b>📦 ارسال و پیش‌فرض‌ها</b>", "/defaults": "<b>📦 ارسال و پیش‌فرض‌ها</b>", "/removelinks": "<b>📦 ارسال و پیش‌فرض‌ها</b>",
		"/panel": "<b>🌐 پنل وب</b>", "/restore": "<b>📥 بازیابی از فایل</b>", "/start": "<b>🏠 مدیریت ربات</b>", "/help": "<b>❓ راهنمای مدیر</b>",
	}
	r, _ := setupStorage(t)
	for cmd, title := range want {
		r.tg.reset()
		r.say(owner, cmd)
		l := r.tg.last()
		if !strings.HasPrefix(l.text, title) || l.kb == nil {
			t.Errorf("%s answered %q", cmd, l.text)
		}
	}
	// the same commands for a stranger stay "unknown"
	r.tg.reset()
	for cmd := range want {
		if cmd == "/start" || cmd == "/help" {
			continue
		}
		r.say(user, cmd)
		if l := r.tg.last(); !strings.Contains(l.text, "نمی‌شناسم") {
			t.Errorf("%s from a stranger answered %q", cmd, l.text)
		}
	}
}

func TestCommandsWithArgumentsStillRunAsBefore(t *testing.T) {
	r := setup(t)
	r.say(owner, "/signature on")
	if l := r.tg.last(); !strings.Contains(l.text, "امضا") || strings.HasPrefix(l.text, "<b>") {
		t.Fatalf("%q", l.text)
	}
}

func TestUsersFlowBanUnbanResetAndUnknown(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.say(701, "hi")
	r.press(owner, "ad:pick")
	if !r.bot.HasPending(ctx, owner) {
		t.Fatal("no pending input")
	}
	r.say(owner, "12") // too short to be an id and nobody's prefix: asks again
	if l := r.tg.last(); !strings.Contains(l.text, "پیدا نشد") || !r.bot.HasPending(ctx, owner) {
		t.Fatalf("an unknown short id must keep asking with a note: %q", l.text)
	}
	// A full id nobody has used the bot with: banning ahead is allowed (the
	// owner's decision, same as /ban), through a confirm that says so.
	r.say(owner, "999999")
	if l := r.tg.last(); !strings.Contains(l.text, "هنوز از ربات استفاده نکرده") || r.bot.HasPending(ctx, owner) {
		t.Fatalf("an unknown id must ask to ban ahead: %q", l.text)
	}
	if u, err := r.st.User(ctx, 999999); err == nil && u.Banned() {
		t.Fatal("asking must not ban")
	}
	r.press(owner, "ad:bny:999999")
	if u, err := r.st.User(ctx, 999999); err != nil || !u.Banned() {
		t.Fatalf("not banned ahead: %v", err)
	}
	r.press(owner, "ad:pick")
	r.say(owner, "701")
	lastIs(t, r, "<b>👤 کاربر</b>")

	r.press(owner, "ad:ban:701")
	lastIs(t, r, "<b>🚫 مسدود کردن</b>")
	if u, _ := r.st.User(ctx, 701); u.Banned() {
		t.Fatal("asking must not ban")
	}
	r.press(owner, "ad:bny:701")
	if u, _ := r.st.User(ctx, 701); !u.Banned() {
		t.Fatal("not banned")
	}
	r.press(owner, "ad:unb:701")
	if u, _ := r.st.User(ctx, 701); u.Banned() {
		t.Fatal("still banned")
	}
	// an admin cannot be banned from here
	r.press(owner, "ad:bny:"+fmtInt(owner))
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert {
		t.Errorf("banning the owner must be refused with an alert: %+v", a)
	}
	// the picker's answer is read too
	r.press(owner, "ad:pick")
	r.bot.Handle(ctx, tg.Update{Message: &tg.Message{MessageID: 2, From: &tg.User{ID: owner}, Chat: tg.Chat{ID: owner, Type: "private"},
		UsersShared: &tg.UsersShared{RequestID: 1, Users: []tg.SharedUser{{UserID: 701}}}}})
	lastIs(t, r, "<b>👤 کاربر</b>")
}

func TestBannedUserListAndPermissionsOfUsersScreens(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.say(701, "hi")
	must(t, r.st.BanUser(ctx, 701, owner, "spam"))
	r.press(owner, "ad:ls:b:0")
	l := lastIs(t, r, "<b>👥 مسدودشده‌ها</b>")
	if !hasBtn(l, "ad:ur:701") {
		t.Fatalf("no chip for the banned user: %v", buttons(l))
	}
	// an admin who may not manage users gets nothing
	must(t, r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 2002, Perms: admin.Perms{ManageCodes: true}}, owner))
	r.tg.reset()
	r.press(2002, "ad:ban:701")
	r.press(2002, "ad:bny:701")
	r.press(2002, "ad:ur:701")
	if len(r.tg.out) != 0 {
		t.Fatalf("a lost permission must be ignored: %+v", r.tg.out)
	}
}

func TestUserMessageInputSendsAndReportsABlockedUser(t *testing.T) {
	r := setup(t)
	r.say(701, "hi")
	r.press(owner, "ad:msg:701")
	r.tg.reset()
	r.say(owner, "سلام <b>")
	var gotUser bool
	for _, s := range r.tg.out {
		if s.chat == 701 && s.text == "سلام &lt;b&gt;" {
			gotUser = true
		}
	}
	if !gotUser {
		t.Fatalf("the user did not get the escaped text: %+v", r.tg.out)
	}
	lastIs(t, r, "<b>👤 کاربر</b>")

	r.tg.blocked[701] = true
	r.press(owner, "ad:msg:701")
	r.say(owner, "دوباره")
	if l := r.tg.last(); !strings.Contains(l.text, "بلاک کرده") {
		t.Fatalf("%q", l.text)
	}
}

func TestCancelDuringAnInputReturnsToTheScreen(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	for _, c := range []struct{ open, back string }{
		{"ad:pick", "<b>👥 کاربران</b>"}, {"ad:add", "<b>🛡 ادمین‌ها</b>"}, {"se:i:sg", "<b>✍️ امضا</b>"},
		{"se:i:ad", "<b>📦 ارسال و پیش‌فرض‌ها</b>"}, {"se:i:cap", "<b>📤 آپلودِ کاربران</b>"}, {"se:i:pva", "<b>👁 کانال‌های پیش‌نمایش</b>"},
	} {
		r.press(owner, c.open)
		if !r.bot.HasPending(ctx, owner) {
			t.Fatalf("%s left nothing pending", c.open)
		}
		r.press(owner, "in:c")
		lastIs(t, r, c.back)
		if r.bot.HasPending(ctx, owner) {
			t.Fatalf("%s: cancel left it pending", c.open)
		}
	}
	r.press(owner, "ad:pick")
	r.say(owner, "/cancel")
	if r.bot.HasPending(ctx, owner) {
		t.Fatal("/cancel left the input pending")
	}
}

func TestAddingAndRemovingAnAdmin(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.press(owner, "ad:add")
	r.say(owner, "abc")
	if l := r.tg.last(); !strings.Contains(l.text, "⚠️") {
		t.Fatalf("a non-number must keep asking: %q", l.text)
	}
	r.say(owner, "555")
	l := lastIs(t, r, "<b>🛡 افزودن ادمین</b>")
	if !hasBtn(l, "ad:ap:555:33") { // codes flipped on, stats already on
		t.Fatalf("the permission chips: %v", buttons(l))
	}
	if _, err := r.st.Admin(ctx, 555); err == nil {
		t.Fatal("choosing a person must not make them an admin yet")
	}
	r.press(owner, "ad:as:555:33")
	a, err := r.st.Admin(ctx, 555)
	if err != nil || !a.Perms.ManageCodes || !a.Perms.ViewStats || a.Perms.ManageSettings {
		t.Fatalf("saved %+v %v", a, err)
	}
	r.press(owner, "ad:rm:555")
	lastIs(t, r, "<b>🗑 حذف ادمین</b>")
	if _, err := r.st.Admin(ctx, 555); err != nil {
		t.Fatal("asking must not remove")
	}
	r.press(owner, "ad:ry:555")
	if _, err := r.st.Admin(ctx, 555); err == nil {
		t.Fatal("not removed")
	}
	// the owner can be neither edited nor removed
	r.press(owner, "ad:rm:"+fmtInt(owner))
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert {
		t.Errorf("%+v", a)
	}
	r.press(owner, "ad:as:"+fmtInt(owner)+":0")
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert {
		t.Errorf("%+v", a)
	}
}

func TestAnAdminCannotGrantWhatTheyLack(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	must(t, r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 2003, Perms: admin.Perms{ManageAdmins: true, ViewStats: true}}, owner))
	r.press(2003, "ad:o:777")
	l := r.tg.last()
	if hasBtn(l, "ad:ap:777:1") || hasBtn(l, "ad:ap:777:34") {
		t.Fatalf("a permission the granter lacks must not be offered: %v", buttons(l))
	}
	r.press(2003, "ad:as:777:1") // forged: codes
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert {
		t.Fatalf("a forged grant must be refused: %+v", a)
	}
	if _, err := r.st.Admin(ctx, 777); err == nil {
		t.Fatal("the forged grant went through")
	}
}

func TestSettingsButtonsChangeTheStore(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.press(owner, "se:t:pr")
	if d, _ := r.st.DeliverySettings(ctx); !d.DefaultProtect {
		t.Fatal("protect default not on")
	}
	r.press(owner, "se:s:ad:30s")
	if d, _ := r.st.DeliverySettings(ctx); d.DefaultAutoDeleteSeconds != 30 {
		t.Fatalf("autodel = %d", d.DefaultAutoDeleteSeconds)
	}
	r.press(owner, "se:i:ad")
	r.say(owner, "۴۵") // Persian digits are fine
	if d, _ := r.st.DeliverySettings(ctx); d.DefaultAutoDeleteSeconds != 45 {
		t.Fatalf("typed autodel = %d", d.DefaultAutoDeleteSeconds)
	}
	r.press(owner, "se:i:ad")
	r.say(owner, "172801")
	if l := r.tg.last(); !strings.Contains(l.text, "48 ساعت") || !r.bot.HasPending(ctx, owner) {
		t.Fatalf("E04: %q", l.text)
	}
	r.press(owner, "in:c")
	r.press(owner, "se:i:sg")
	r.say(owner, "ما {code}")
	if d, _ := r.st.DeliverySettings(ctx); !d.SignatureOn || d.Signature != "ما {code}" {
		t.Fatalf("signature %+v", d)
	}
	r.press(owner, "se:sg:c")
	if d, _ := r.st.DeliverySettings(ctx); d.SignatureOn || d.Signature != "" {
		t.Fatalf("signature %+v", d)
	}
	r.press(owner, "se:i:px")
	r.say(owner, "Bad Prefix")
	if l := r.tg.last(); !strings.Contains(l.text, "⚠️") {
		t.Fatalf("%q", l.text)
	}
	r.say(owner, "ux_")
	if v, _ := r.st.Setting(ctx, bot.SettingCodePrefix); v != "ux_" {
		t.Fatalf("prefix = %q", v)
	}
	r.press(owner, "se:so:2")
	if r.sp.offered != 2 {
		t.Fatalf("offered = %d", r.sp.offered)
	}
	if v, _ := r.st.Setting(ctx, "ads.offered_slots"); v != "2" {
		t.Fatalf("offered setting = %q", v)
	}
}

func TestPausingTheBotAsksFirst(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.press(owner, "se:ps")
	lastIs(t, r, "<b>⏸ خاموش‌کردن ربات</b>")
	if v, _ := r.st.Setting(ctx, bot.SettingPaused); v == "1" {
		t.Fatal("asking must not pause")
	}
	r.press(owner, "se:psy")
	if v, _ := r.st.Setting(ctx, bot.SettingPaused); v != "1" {
		t.Fatal("not paused")
	}
	r.press(owner, "se:pr")
	if v, _ := r.st.Setting(ctx, bot.SettingPaused); v != "0" {
		t.Fatal("not resumed")
	}
}

func TestBulkToolNeedsTheTypedPhraseAndKeepsAsking(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.press(owner, "se:bg:pr:1")
	l := lastIs(t, r, "<b>🧰 تأیید ابزار انبوه</b>")
	if !strings.Contains(l.text, "PROTECT 1") {
		t.Fatalf("the phrase must be shown: %q", l.text)
	}
	r.say(owner, "protect 5") // wrong number
	if !r.bot.HasPending(ctx, owner) || !strings.Contains(r.tg.last().text, "⚠️") {
		t.Fatalf("a wrong phrase must keep asking: %q", r.tg.last().text)
	}
	if c := r.code(t, "abc"); c.ProtectContent {
		t.Fatal("changed before the phrase")
	}
	r.say(owner, "protect 1")
	if c := r.code(t, "abc"); !c.ProtectContent {
		t.Fatal("not applied")
	}
	lastIs(t, r, "<b>✅ انجام شد</b>")
	// the delete-all tool is the same and also writes the audit log
	r.press(owner, "se:b:da")
	r.say(owner, "DELETE 1")
	if rows, _ := r.st.AuditLog(ctx, 20, 0); len(rows) == 0 {
		t.Fatal("no audit rows")
	}
	// reset-downloads needs the users permission
	must(t, r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 2004, Perms: admin.Perms{ManageCodes: true}}, owner))
	r.tg.reset()
	r.press(2004, "se:b:rd")
	if len(r.tg.out) != 0 {
		t.Fatalf("a codes admin must not reach the reset tool: %+v", r.tg.out)
	}
}

func TestStorageScreenSetsAndSwitchesOffTheChannel(t *testing.T) {
	r, s := setupStorage(t)
	ctx := context.Background()
	r.press(owner, "se:st")
	lastIs(t, r, "<b>🗄 کانال ذخیره</b>")
	r.press(owner, "se:i:st")
	r.say(owner, "-700") // the bot is not an admin there
	if l := r.tg.last(); !strings.Contains(l.text, "⚠️") || !r.bot.HasPending(ctx, owner) {
		t.Fatalf("E06: %q", l.text)
	}
	s.rights[-700] = tgfiles.Rights{ChatID: -700, Title: "کانال من", Reason: tgfiles.ReasonOK}
	r.bot.Handle(ctx, tg.Update{Message: &tg.Message{MessageID: 3, From: &tg.User{ID: owner}, Chat: tg.Chat{ID: owner, Type: "private"},
		ForwardFromChat: &tg.Chat{ID: -700, Title: "کانال من"}}}) // a forwarded post names the channel
	if chat, _ := r.st.StorageChat(ctx); chat != -700 {
		t.Fatalf("storage chat = %d", chat)
	}
	r.press(owner, "se:st:off")
	if chat, _ := r.st.StorageChat(ctx); chat != -700 {
		t.Fatal("asking must not switch it off")
	}
	r.press(owner, "se:st:offy")
	if chat, _ := r.st.StorageChat(ctx); chat != 0 {
		t.Fatalf("storage chat = %d", chat)
	}
}

func TestBackupButtonSendsTheFileAndRestoreAsksForOne(t *testing.T) {
	r, s := setupStorage(t)
	r.press(owner, "bk:go")
	if len(s.docs) != 1 || s.docs[0].chat != owner {
		t.Fatalf("docs = %+v", s.docs)
	}
	r.press(owner, "bk:rs")
	lastIs(t, r, "<b>📥 بازیابی از فایل</b>")
	if !r.bot.HasPending(context.Background(), owner) {
		t.Fatal("not waiting for the file")
	}
	// a file that is not a backup: the prompt again with the reason, still waiting
	s.files["junk"] = []byte("not json")
	r.sendDoc(owner, "junk")
	if l := r.tg.last(); !strings.Contains(l.text, "پشتیبانِ این ربات نیست") || !r.bot.HasPending(context.Background(), owner) {
		t.Fatalf("E12: %q", l.text)
	}
	r.press(owner, "in:c")
	lastIs(t, r, "<b>💾 پشتیبان</b>")
}

func TestStatsScreenAndTopCodes(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.press(owner, "st:h")
	l := lastIs(t, r, "<b>📊 آمار</b>")
	if !strings.Contains(l.text, "کاربران:") || !hasBtn(l, "st:top") || !hasBtn(l, "st:rp") {
		t.Fatalf("%q %v", l.text, buttons(l))
	}
	r.press(owner, "st:top")
	lastIs(t, r, "<b>📈 کدهای پرطرفدار</b>")
}

func TestOldCallbacksOfTheReplacedScreensStillAnswer(t *testing.T) {
	r, _ := setupStorage(t)
	r.say(owner, "/restore admins") // the old form with an argument still starts the flow
	if !r.bot.HasPending(context.Background(), owner) {
		t.Fatal("/restore admins did not start the flow")
	}
	r.press(owner, "rst:no") // nothing to confirm: the expired answer, not a crash
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert {
		t.Fatalf("%+v", a)
	}
}

// ── the command menu ───────────────────────────────────────────────────────

type scopeTG struct {
	*fakeTG
	mu      sync.Mutex
	menus   map[int64][]tg.BotCommand
	deleted []int64
	deflt   []tg.BotCommand
}

func (s *scopeTG) SetMyCommandsForChat(_ context.Context, chat int64, cmds []tg.BotCommand) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.menus[chat] = cmds
	return nil
}
func (s *scopeTG) DeleteMyCommandsForChat(_ context.Context, chat int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.menus, chat)
	s.deleted = append(s.deleted, chat)
	return nil
}
func (s *scopeTG) SetMyCommands(_ context.Context, cmds []tg.BotCommand) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deflt = cmds
	return nil
}

func setupScoped(t *testing.T) (*rig, *scopeTG) {
	t.Helper()
	r := setup(t)
	s := &scopeTG{fakeTG: r.tg, menus: map[int64][]tg.BotCommand{}}
	b, err := bot.New(s, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r, s
}

func names(cmds []tg.BotCommand) string {
	var out []string
	for _, c := range cmds {
		out = append(out, c.Command)
	}
	return strings.Join(out, ",")
}

func TestSetCommandsFitsLimits(t *testing.T) {
	all := admin.Admin{IsOwner: true}
	for _, set := range [][]tg.BotCommand{bot.DefaultCommands(), bot.AdminCommands(all)} {
		known := map[string]bool{}
		for _, n := range bot.CommandNames() {
			known[n] = true
		}
		for _, c := range set {
			if n := len(c.Command); n < 1 || n > 32 || c.Command != strings.ToLower(c.Command) {
				t.Errorf("command name %q", c.Command)
			}
			if n := len([]rune(c.Description)); n < 1 || n > 256 {
				t.Errorf("description of %q is %d chars", c.Command, n)
			}
			if !known[c.Command] {
				t.Errorf("/%s is advertised but the bot does not answer it", c.Command)
			}
		}
	}
	if got := names(bot.AdminCommands(admin.Admin{Perms: admin.Perms{ViewStats: true}})); got != "start,help,cancel,stats" {
		t.Errorf("stats-only admin menu = %s", got)
	}
	if got := names(bot.AdminCommands(all)); got != "start,help,cancel,newcode,codes,stats" {
		t.Errorf("owner menu = %s", got)
	}
}

func TestAdminMenusAreSetAtStartupAndWhenAdminsChange(t *testing.T) {
	r, s := setupScoped(t)
	ctx := context.Background()
	must(t, r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 2001, Perms: admin.Perms{ViewStats: true}}, owner))
	r.bot.SyncCommands(ctx)
	if names(s.deflt) != "start,help,cancel" {
		t.Errorf("default menu = %s", names(s.deflt))
	}
	if names(s.menus[owner]) != "start,help,cancel,newcode,codes,stats" || names(s.menus[2001]) != "start,help,cancel,stats" {
		t.Errorf("menus = %v", s.menus)
	}
	if _, ok := s.menus[user]; ok {
		t.Error("a non-admin got an admin menu")
	}
	// the button flow adds an admin: their menu appears; removing deletes it
	r.press(owner, "ad:as:555:33")
	if names(s.menus[555]) != "start,help,cancel,newcode,codes,stats" {
		t.Errorf("new admin menu = %s", names(s.menus[555]))
	}
	r.press(owner, "ad:ry:555")
	if _, ok := s.menus[555]; ok {
		t.Error("a removed admin kept the extra menu")
	}
	// the slash command does the same
	r.say(owner, "/admin add 556 stats")
	if names(s.menus[556]) != "start,help,cancel,stats" {
		t.Errorf("slash-added admin menu = %s", names(s.menus[556]))
	}
	r.say(owner, "/admin del 556")
	if _, ok := s.menus[556]; ok {
		t.Error("slash-removed admin kept the menu")
	}
	// /start refreshes the admin's own menu
	delete(s.menus, owner)
	r.say(owner, "/start")
	if _, ok := s.menus[owner]; !ok {
		t.Error("/start did not set the admin's menu")
	}
}
