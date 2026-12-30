package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/bot"
)

// Regressions from the live test of 2026-11-07 (docs/HANDOFF.md).

func TestBanningAnUnknownIdDoesNotMakeAMember(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.say(701, "hi") // one real member
	r.say(owner, "/stats")
	before, _ := r.st.UserStats(ctx)

	r.say(owner, "/ban 111111 spam")
	if !strings.Contains(r.tg.last().text, "مسدود شد") {
		t.Fatalf("ban: %q", r.tg.last().text)
	}
	st, _ := r.st.UserStats(ctx)
	if st.Total != before.Total || st.Reachable != before.Reachable {
		t.Fatalf("stats counted the phantom: before %+v after %+v", before, st)
	}
	if st.Banned != 1 {
		t.Fatalf("the ban itself must be counted: %+v", st)
	}
	all, total, _ := r.st.Users(ctx, "", "", 50, 0)
	for _, u := range all {
		if u.TelegramID == 111111 {
			t.Fatalf("the member list shows the phantom: %+v (total %d)", all, total)
		}
	}
	banned, _, _ := r.st.Users(ctx, "", "banned", 50, 0)
	if len(banned) != 1 || banned[0].TelegramID != 111111 {
		t.Fatalf("the banned filter must list who was banned: %+v", banned)
	}
	ids := audience(t, r.st)
	for _, id := range ids {
		if id == 111111 {
			t.Fatalf("broadcast audience includes the phantom: %v", ids)
		}
	}
	// The broadcast question counts members only.
	r.say(owner, "/bc text hello")
	if strings.Contains(r.tg.last().text, "برای 4 کاربر") || !strings.Contains(r.tg.last().text, "برای 2 کاربر") {
		t.Fatalf("audience in the prompt: %q", r.tg.last().text)
	}
	// The ban still works when they show up, and they become a member then.
	r.say(111111, "hello")
	if got := r.tg.last().text; got != "⛔ دسترسی شما به این ربات مسدود شده است." {
		t.Fatalf("banned person was answered: %q", got)
	}
	st, _ = r.st.UserStats(ctx)
	if st.Total != before.Total+1 {
		t.Fatalf("a person who really came is a member: %+v", st)
	}
	// Unbanning someone never seen leaves nothing behind.
	r.say(owner, "/ban 222222")
	r.say(owner, "/unban 222222")
	st2, _ := r.st.UserStats(ctx)
	if st2.Total != st.Total || st2.Banned != st.Banned {
		t.Fatalf("unban left a row: %+v vs %+v", st, st2)
	}
}

func TestPanelCommand(t *testing.T) {
	r := setup(t)
	r.say(owner, "/panel")
	if got := r.tg.last().text; !strings.Contains(got, "پنل مدیریت ربات") || strings.Contains(got, "فعال نیست") {
		t.Fatalf("unconfigured: %q", got)
	}
	b, err := bot.New(r.tg, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Instance: "inst_bot", PanelURL: "https://panel.example.com/go/inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	r.say(owner, "/panel")
	if l := r.tg.last(); l.kb == nil || l.kb.InlineKeyboard[0][0].URL != "https://panel.example.com/go/inst_bot" {
		t.Fatalf("configured: %+v", l)
	}
}

func TestDeleteAsksFirst(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.say(owner, "/delete abc")
	last := r.tg.last()
	if last.kb == nil || len(last.kb.InlineKeyboard) == 0 {
		t.Fatalf("no confirmation buttons: %+v", last)
	}
	if _, err := r.st.CodeBySlug(ctx, "abc"); err != nil {
		t.Fatal("the code was deleted before the confirmation")
	}
	r.press(owner, "dc:n")
	if _, err := r.st.CodeBySlug(ctx, "abc"); err != nil {
		t.Fatal("'no' deleted the code")
	}
	r.press(user, "dc:y:abc") // a non-admin pressing the button does nothing
	if _, err := r.st.CodeBySlug(ctx, "abc"); err != nil {
		t.Fatal("a stranger deleted the code")
	}
	r.press(owner, "dc:y:abc")
	if _, err := r.st.CodeBySlug(ctx, "abc"); err == nil {
		t.Fatal("confirmed delete did nothing")
	}
}

func TestAWrongBulkPhraseKeepsTheQuestion(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.build(t, "aaa")
	r.say(owner, "/bulk protect on")
	r.say(owner, "yes")
	if !strings.Contains(r.tg.last().text, "چیزی انجام نشد") || !strings.Contains(r.tg.last().text, "/cancel") {
		t.Fatalf("%q", r.tg.last().text)
	}
	r.say(owner, "PROTECT 1")
	c, _ := r.st.CodeBySlug(ctx, "aaa")
	if !c.ProtectContent {
		t.Fatalf("the right phrase after a wrong one must still work: %q", r.tg.last().text)
	}
}

func TestMoveOutOfRangeIsInPersian(t *testing.T) {
	r := setup(t)
	r.three(t)
	r.say(owner, "/move abc 1 9")
	got := r.tg.last().text
	if strings.Contains(got, "store") || strings.Contains(got, "positions") || !strings.Contains(got, "1 و 3") {
		t.Fatalf("%q", got)
	}
}

func TestWarnResetBothForms(t *testing.T) {
	r := setup(t)
	for _, line := range []string{"/warn reset", "/warn text reset"} {
		r.say(owner, "/warn text custom {sec}")
		r.say(owner, line)
		if !strings.Contains(r.tg.last().text, "پیش‌فرض") {
			t.Fatalf("%s: %q", line, r.tg.last().text)
		}
	}
}

func TestAdminActionsAreAudited(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.three(t)
	old, _ := r.st.AuditLog(ctx, 1, 0)
	var after int64
	if len(old) > 0 {
		after = old[0].ID
	}
	for _, line := range []string{
		"/move abc 1 2", "/protect abc on", "/cap abc 5", "/ban 777", "/text text.help hello", "/welcome hi",
		"/plan add 5 IRT 30 Monthly", "/payset card 6037997777777773", "/bc text hello", "/defaults protect on",
	} {
		r.say(owner, line)
	}
	r.say(owner, "/delete abc")
	r.press(owner, "dc:y:abc")
	got := map[string]bool{}
	rows, err := r.st.AuditLog(ctx, 100, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range rows {
		if a.ID <= after {
			continue
		}
		got[a.Action] = true
		if a.Actor != owner {
			t.Errorf("audit actor %d for %s", a.Actor, a.Action)
		}
		if strings.Contains(a.Detail+a.Target, "6037997777777773") {
			t.Errorf("a secret value reached the audit log: %+v", a)
		}
	}
	for _, want := range []string{"code.item.move", "code.save", "user.ban", "settings.set", "plan.create", "broadcast.create", "delivery.settings", "code.delete"} {
		if !got[want] {
			t.Errorf("no audit row %q; have %v", want, got)
		}
	}
}
