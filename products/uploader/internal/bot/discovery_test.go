package bot_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot"
)

// ── Lane D through the bot ─────────────────────────────────────────────────

type menuSent struct {
	chat int64
	text string
	rows [][]string
}

// menuTG adds the reply-keyboard sender to the shared fake.
type menuTG struct {
	*fakeTG
	mu2   sync.Mutex
	menus []menuSent
}

func (m *menuTG) SendMenu(_ context.Context, chat int64, text string, rows [][]string) (tg.Message, error) {
	m.mu2.Lock()
	defer m.mu2.Unlock()
	m.menus = append(m.menus, menuSent{chat, text, rows})
	return tg.Message{MessageID: 1}, nil
}

// setupD is setup() with the lane's tables emptied, a controllable clock and a
// Telegram that can send menus.
func setupD(t *testing.T) (*rig, *menuTG) {
	t.Helper()
	r := setup(t)
	clear := func() {
		conn, err := pgx.Connect(context.Background(), os.Getenv("UPLOADER_TEST_OWNER_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(context.Background())
		_, _ = conn.Exec(context.Background(), `select set_config('uploader.instance', 'inst_bot', false)`)
		if _, err := conn.Exec(context.Background(), `delete from reports; delete from audit_log; delete from instance_locks; delete from memberships`); err != nil {
			t.Fatal(err)
		}
	}
	clear()
	t.Cleanup(clear)
	mt := &menuTG{fakeTG: r.tg}
	b, err := bot.New(mt, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return r, mt
}

func (r *rig) set(t *testing.T, kv map[string]string) {
	t.Helper()
	for k, v := range kv {
		if err := r.st.SetSetting(context.Background(), k, v); err != nil {
			t.Fatal(err)
		}
	}
	r.bot.ForgetTexts()
}

func (r *rig) lastKB() []string {
	var out []string
	if kb := r.tg.last().kb; kb != nil {
		for _, row := range kb.InlineKeyboard {
			for _, b := range row {
				out = append(out, b.Text+"|"+b.CallbackData)
			}
		}
	}
	return out
}

func hasPrefixIn(list []string, p string) bool {
	for _, s := range list {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

// build a free code and a gated one, deliver the free one to a few people.
func (r *rig) twoCodes(t *testing.T) {
	t.Helper()
	r.build(t, "free1")
	r.build(t, "secret1")
	r.say(owner, "/password secret1 pw")
	r.tg.reset()
}

func TestListsAreOffByDefaultAndShowUngatedCodesOnlyWhenOn(t *testing.T) {
	r, _ := setupD(t)
	r.twoCodes(t)

	r.say(user, "/newest")
	if !strings.Contains(r.tg.last().text, "نمی‌شناسم") {
		t.Fatalf("a list that is off must look like an unknown command: %q", r.tg.last().text)
	}
	r.set(t, map[string]string{"menu.newest.on": "1"})
	r.say(user, "/newest")
	kb := r.lastKB()
	if !hasPrefixIn(kb, "dl:free1") || hasPrefixIn(kb, "secret1") {
		t.Fatalf("list must hold the free code and not the password-protected one: %v", kb)
	}
	// Pressing a result goes through the full gate.
	r.tg.reset()
	r.press(user, "dl:free1")
	if len(r.tg.files()) != 1 {
		t.Fatalf("delivered %v", r.tg.files())
	}
	// A gated code reached through a crafted button still asks for its password.
	r.tg.reset()
	r.press(user, "dl:secret1")
	if len(r.tg.files()) != 0 || !strings.Contains(r.tg.last().text, "رمز") {
		t.Fatalf("gate bypassed: %+v", r.tg.last())
	}
}

func TestPopularAndTopUseRealDeliveryCounts(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "aaa")
	r.build(t, "bbb")
	r.set(t, map[string]string{"menu.popular.on": "1", "menu.top.on": "1", "buttons.count": "1"})
	r.say(user, "/popular")
	if !strings.Contains(r.tg.last().text, "موردی برای نمایش نیست") {
		t.Fatalf("nothing was delivered yet, so nothing is popular: %q", r.tg.last().text)
	}
	for i := int64(0); i < 3; i++ {
		r.say(100+i, "bbb")
	}
	r.say(user, "aaa")
	r.say(user, "/top")
	kb := r.lastKB()
	if len(kb) != 2 || !strings.HasPrefix(kb[0], "A file · 3|dl:bbb") || !strings.Contains(kb[1], "· 1") {
		t.Fatalf("real counts, most first: %v", kb)
	}
}

func TestAMandatoryLibraryLockHidesTheListsAndSearch(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	r.set(t, map[string]string{"menu.newest.on": "1"})
	r.say(user, "/newest")
	if !hasPrefixIn(r.lastKB(), "free1") {
		t.Fatalf("setup: %v", r.lastKB())
	}
	ls, ok := any(r.st).(interface {
		UpsertLock(context.Context, forcejoin.Lock) (forcejoin.Lock, error)
	})
	if !ok {
		t.Fatal("store has no library")
	}
	if _, err := ls.UpsertLock(context.Background(), forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: -100, Title: "T", URL: "https://t.me/x", CreatedBy: 1}); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.say(user, "/newest")
	if r.tg.last().kb != nil || !strings.Contains(r.tg.last().text, "موردی") {
		t.Fatalf("lists must be hidden while a mandatory lock gates everything: %+v", r.tg.last())
	}
	r.set(t, map[string]string{"menu.search.on": "1"})
	r.say(user, "/search free")
	if r.tg.last().kb != nil {
		t.Fatalf("search must be hidden too: %+v", r.tg.last())
	}
}

func TestSearchFindsByCaptionAndMediaWordButNeverGatedCodes(t *testing.T) {
	r, _ := setupD(t)
	r.say(owner, "/newcode movie1 Holiday")
	r.sendDoc(owner, "F1")
	r.say(owner, "/done")
	r.build(t, "hidden1")
	r.say(owner, "/password hidden1 pw")
	r.tg.reset()

	r.say(user, "/search holiday")
	if !hasPrefixIn(r.lastKB(), "dl:movie1") {
		t.Fatalf("by title: %v / %q", r.lastKB(), r.tg.last().text)
	}
	r.say(user, "/search document")
	if !hasPrefixIn(r.lastKB(), "dl:movie1") || hasPrefixIn(r.lastKB(), "hidden1") {
		t.Fatalf("by media word, gated excluded: %v", r.lastKB())
	}
	r.say(user, "/search hidden1")
	if r.tg.last().kb != nil {
		t.Fatalf("a gated code must not be found: %+v", r.tg.last())
	}
	// Text search through the menu button.
	r.set(t, map[string]string{"menu.on": "1"})
	r.say(user, "🔍 جستجو")
	if !strings.Contains(r.tg.last().text, "بخشی از عنوان") {
		t.Fatalf("prompt: %q", r.tg.last().text)
	}
	r.say(user, "holiday")
	if !hasPrefixIn(r.lastKB(), "dl:movie1") {
		t.Fatalf("results: %v", r.lastKB())
	}
}

func TestTheMenuKeyboardAndTheStartButtons(t *testing.T) {
	r, mt := setupD(t)
	r.say(user, "/start")
	if len(mt.menus) != 0 {
		t.Fatal("the menu is off by default")
	}
	r.set(t, map[string]string{"menu.on": "1", "menu.newest.on": "1", "menu.help.label": "کمک"})
	r.say(user, "/start")
	if len(mt.menus) != 1 {
		t.Fatalf("menu not sent: %+v", mt.menus)
	}
	rows := mt.menus[0].rows
	if len(rows) != 4 || len(rows[0]) != 1 || rows[2][0] != "کمک" || rows[2][1] != "💬 پشتیبانی" {
		t.Fatalf("rows: %v", rows)
	}
	// URL buttons under the welcome: the keyboard then comes on a second message.
	r.set(t, map[string]string{"start.buttons": "Site|https://example.com\nbad line"})
	mt.menus = nil
	r.tg.reset()
	r.say(user, "/start")
	if len(mt.menus) != 1 || !strings.Contains(mt.menus[0].text, "یکی از گزینه") {
		t.Fatalf("menus %+v", mt.menus)
	}
	var found bool
	for _, s := range r.tg.out {
		if s.kb != nil && len(s.kb.InlineKeyboard) == 1 && s.kb.InlineKeyboard[0][0].URL == "https://example.com" {
			found = true
		}
	}
	if !found {
		t.Fatal("start button missing")
	}
	// Pressing a menu label answers; help and support are their texts.
	r.tg.reset()
	r.say(user, "کمک")
	if !strings.HasPrefix(r.tg.last().text, "<b>❓ راهنما</b>") || !strings.Contains(r.tg.last().text, "عضو شدم") {
		t.Fatalf("help: %q", r.tg.last().text)
	}
	r.set(t, map[string]string{"menu.on": "0"})
	r.tg.reset()
	r.say(user, "💬 پشتیبانی") // menu off: it is just text, i.e. an unknown code
	if strings.Contains(r.tg.last().text, "پشتیبانی با ادمین") {
		t.Fatal("a hidden menu must not answer")
	}
}

func TestACustomTextReplacesTheDefaultAndIsEscaped(t *testing.T) {
	r, _ := setupD(t)
	r.say(user, "nothing-here")
	if r.tg.last().text != "<b>⚠️ کدی با این نام پیدا نشد</b>\n\nکد را دوباره بررسی کنید." {
		t.Fatalf("default: %q", r.tg.last().text)
	}
	r.say(owner, "/text text.not_found نه <b> پیدا شد")
	if !strings.Contains(r.tg.last().text, "ذخیره") {
		t.Fatalf("save: %q", r.tg.last().text)
	}
	r.say(user, "nothing-here")
	if r.tg.last().text != "نه &lt;b&gt; پیدا شد" {
		t.Fatalf("override must be escaped plain text: %q", r.tg.last().text)
	}
	r.say(owner, "/text reset text.not_found")
	r.say(user, "nothing-here")
	if !strings.Contains(r.tg.last().text, "کدی با این نام پیدا نشد") {
		t.Fatalf("reset: %q", r.tg.last().text)
	}
}

func TestTheTextCommandRefusesKeysOutsideTheWhitelist(t *testing.T) {
	r, _ := setupD(t)
	for _, line := range []string{"/text bot.paused 1", "/text lock.-100 x", "/text menu.newest.label /evil", "/text spam.delay_s abc", "/text start.buttons nolink"} {
		r.say(owner, line)
		if strings.Contains(r.tg.last().text, "ذخیره شد") {
			t.Fatalf("%s was accepted", line)
		}
	}
	if v, _ := r.st.Setting(context.Background(), "bot.paused"); v != "" {
		t.Fatal("the pause flag was written through the text command")
	}
	// Two buttons may not share a label.
	r.say(owner, "/text menu.help.label "+"🔍 جستجو")
	if strings.Contains(r.tg.last().text, "ذخیره شد") {
		t.Fatal("duplicate labels accepted")
	}
	// A non-admin sees an unknown command.
	r.say(user, "/text welcome x")
	if !strings.Contains(r.tg.last().text, "نمی‌شناسم") {
		t.Fatalf("%q", r.tg.last().text)
	}
}

func TestInlineSearchCanBeSwitchedOff(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	var got int
	rec := &inlineCountTG{menuTG: &menuTG{fakeTG: r.tg}, n: &got}
	b, _ := bot.New(rec, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Instance: "inst_bot"}, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	q := tg.Update{InlineQuery: &tg.InlineQuery{ID: "q", From: tg.User{ID: user}, Query: "free"}}
	b.Handle(context.Background(), q)
	if got != 1 {
		t.Fatalf("results with inline on: %d", got)
	}
	r.set(t, map[string]string{"inline.on": "0"})
	b.Handle(context.Background(), q)
	if got != 0 {
		t.Fatalf("results with inline off: %d", got)
	}
}

type inlineCountTG struct {
	*menuTG
	n *int
}

func (i *inlineCountTG) AnswerInlineQuery(_ context.Context, _ string, res []tg.InlineResult) error {
	*i.n = len(res)
	return nil
}

// ── buttons under the file ─────────────────────────────────────────────────

func TestNoButtonsUnlessTheRenterTurnsThemOn(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	r.say(user, "free1")
	if out := r.tg.out; len(out) != 2 || out[0].kb != nil || out[1].kb != nil || !strings.Contains(out[1].text, "30 ثانیه") {
		t.Fatalf("expected the file and its deletion notice without buttons: %+v", out)
	}
}

func TestLikeAndDislikeAreRealOnePerPersonAndNeedTheFile(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	r.set(t, map[string]string{"buttons.like": "1", "buttons.count": "1"})
	r.say(user, "free1")
	kb := r.lastKB()
	if len(kb) != 2 || kb[0] != "👍 0|vu:free1" || kb[1] != "👎 0|vd:free1" {
		t.Fatalf("buttons after the file: %v", kb)
	}
	if !strings.Contains(r.tg.last().text, "1 دریافت") {
		t.Fatalf("real download count: %q", r.tg.last().text)
	}
	r.press(user, "vu:free1")
	if !hasPrefixIn(r.lastKB(), "👍 1|") {
		t.Fatalf("after like: %v", r.lastKB())
	}
	r.press(user, "vd:free1") // switches
	if k := r.lastKB(); !hasPrefixIn(k, "👍 0|") || !hasPrefixIn(k, "👎 1|") {
		t.Fatalf("after switching: %v", k)
	}
	r.press(user, "vd:free1") // takes it back
	if !hasPrefixIn(r.lastKB(), "👎 0|") {
		t.Fatalf("after taking back: %v", r.lastKB())
	}
	// Someone who never received the file cannot vote, and an unknown code answers the same.
	r.tg.reset()
	r.press(777, "vu:free1")
	r.press(777, "vu:nothing")
	if len(r.tg.out) != 0 {
		t.Fatalf("a stranger changed the buttons: %+v", r.tg.out)
	}
}

func TestVotesArePerPersonUnderConcurrentPresses(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	r.set(t, map[string]string{"buttons.like": "1"})
	for i := int64(0); i < 20; i++ {
		r.say(100+i, "free1")
	}
	var wg sync.WaitGroup
	for i := int64(0); i < 20; i++ {
		wg.Add(1)
		go func(i int64) {
			defer wg.Done()
			r.press(100+i, "vu:free1")
		}(i)
	}
	wg.Wait()
	c, _ := r.st.CodeBySlug(context.Background(), "free1")
	got, _ := r.st.VoteCountsFor(context.Background(), c.ID)
	if got.Likes != 20 || got.Dislikes != 0 {
		t.Fatalf("20 people liked once each: %+v", got)
	}
	// The same person pressing twice at once ends with one row, never two.
	var wg2 sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg2.Add(1)
		go func() { defer wg2.Done(); r.press(100, "vd:free1") }()
	}
	wg2.Wait()
	got, _ = r.st.VoteCountsFor(context.Background(), c.ID)
	if got.Likes+got.Dislikes < 19 || got.Likes+got.Dislikes > 20 {
		t.Fatalf("one person, one row: %+v", got)
	}
}

func TestResendRunsTheGateAndTheLimitAgain(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	r.say(owner, "/limit free1 2")
	r.set(t, map[string]string{"buttons.resend": "1"})
	r.say(user, "free1")
	if !hasPrefixIn(r.lastKB(), "rs:free1") {
		t.Fatalf("%v", r.lastKB())
	}
	r.tg.reset()
	r.press(user, "rs:free1")
	if len(r.tg.files()) != 1 {
		t.Fatalf("second delivery: %v", r.tg.files())
	}
	r.tg.reset()
	r.press(user, "rs:free1")
	if len(r.tg.files()) != 0 || !strings.Contains(r.tg.last().text, "اندازهٔ مجاز") {
		t.Fatalf("the limit must hold on resend: %+v", r.tg.last())
	}
}

func TestAReportGoesOnlyToAdminsWhoMayActOnIt(t *testing.T) {
	r, _ := setupD(t)
	ctx := context.Background()
	for id, p := range map[int64]admin.Perms{
		2001: {ManageCodes: true},                    // gets it, no ban button
		2002: {ManageCodes: true, ManageUsers: true}, // gets it with the ban button
		2003: {ViewStats: true},                      // must not get it
		2004: {Broadcast: true},                      // must not get it
	} {
		if err := r.st.SaveAdmin(ctx, admin.Admin{TelegramID: id, Perms: p}, owner); err != nil {
			t.Fatal(err)
		}
	}
	r.build(t, "free1")
	r.set(t, map[string]string{"buttons.report": "1"})
	r.say(user, "free1")
	r.tg.reset()
	r.press(user, "rp:free1")
	for _, id := range []int64{owner, 2001, 2002} {
		if len(r.sentTo(id)) != 1 {
			t.Fatalf("admin %d should have been told: %v", id, r.sentTo(id))
		}
	}
	for _, id := range []int64{2003, 2004} {
		if len(r.sentTo(id)) != 0 {
			t.Fatalf("admin %d holds no right permission", id)
		}
	}
	hasBan := func(id int64) bool {
		kb := r.sentTo(id)[0].kb
		for _, row := range kb.InlineKeyboard {
			for _, b := range row {
				if strings.HasPrefix(b.CallbackData, "ra:b:") {
					return true
				}
			}
		}
		return false
	}
	if hasBan(2001) || !hasBan(2002) {
		t.Fatal("the ban button belongs to admins who may manage users")
	}
	// Pressing report twice is one report and one fan-out.
	n := len(r.tg.out)
	r.press(user, "rp:free1")
	if len(r.tg.out) != n {
		t.Fatal("a second report was fanned out")
	}
	// Someone who never got the file cannot report.
	r.press(555, "rp:free1")
	if len(r.tg.out) != n {
		t.Fatal("a stranger reported")
	}
}

func TestReportActionsNeedThePermissionAndRunOnce(t *testing.T) {
	r, _ := setupD(t)
	ctx := context.Background()
	_ = r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 2001, Perms: admin.Perms{ManageCodes: true}}, owner)
	r.build(t, "free1")
	r.set(t, map[string]string{"buttons.report": "1"})
	r.say(user, "free1")
	r.press(user, "rp:free1")
	reps, _ := r.st.Reports(ctx, true, 10)
	if len(reps) != 1 {
		t.Fatalf("%+v", reps)
	}
	id := strconv.FormatInt(reps[0].ID, 10)
	// An admin without manage_users cannot ban.
	r.press(2001, "ra:b:"+id)
	if open, _ := r.st.Reports(ctx, true, 10); len(open) != 1 {
		t.Fatal("ban went through without the permission")
	}
	// A user who is not an admin gets nothing.
	r.press(user, "ra:d:"+id)
	if _, err := r.st.CodeBySlug(ctx, "free1"); err != nil {
		t.Fatal("a non-admin deleted a code")
	}
	// Delete: the code goes, the audit row exists, a second admin is told it is done.
	r.press(2001, "ra:d:"+id)
	if _, err := r.st.CodeBySlug(ctx, "free1"); err == nil {
		t.Fatal("code not deleted")
	}
	r.press(owner, "ra:d:"+id)
	rows := mustAudit(t, r)
	if len(rows) != 1 || rows[0].Action != "report.code_deleted" || rows[0].Actor != 2001 {
		t.Fatalf("audit: %+v", rows)
	}
}

// ── throttle ───────────────────────────────────────────────────────────────

func TestTheRequestThrottleLimitsUsersButNotAdmins(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	r.set(t, map[string]string{"spam.delay_s": "30"})
	r.say(user, "free1")
	r.say(user, "free1")
	if len(r.tg.files()) != 1 {
		t.Fatalf("second request inside the window: %v", r.tg.files())
	}
	if !strings.Contains(r.tg.last().text, "کمی صبر کنید") {
		t.Fatalf("%q", r.tg.last().text)
	}
	r.say(owner, "free1")
	r.say(owner, "free1")
	if len(r.tg.files()) != 3 {
		t.Fatalf("admins are exempt: %v", r.tg.files())
	}
	*r.nowRef = r.nowRef.Add(31 * time.Second)
	r.say(user, "free1")
	if len(r.tg.files()) != 4 {
		t.Fatalf("after the window: %v", r.tg.files())
	}
}

// ── bulk and resets ────────────────────────────────────────────────────────

func mustAudit(t *testing.T, r *rig) []auditRow {
	t.Helper()
	rows, err := r.st.AuditLog(context.Background(), 50, 0)
	if err != nil {
		t.Fatal(err)
	}
	// These tests are about the report/bulk/reset families; the rows every
	// other admin action writes are covered by TestAdminActionsAreAudited.
	out := []auditRow{}
	for _, a := range rows {
		if strings.HasPrefix(a.Action, "bulk.") || strings.HasPrefix(a.Action, "report.") || strings.HasPrefix(a.Action, "downloads.") {
			out = append(out, auditRow{Actor: a.Actor, Action: a.Action, Target: a.Target, Detail: a.Detail})
		}
	}
	return out
}

type auditRow struct {
	Actor                  int64
	Action, Target, Detail string
}

func TestBulkToolsNeedThePermissionAndATypedConfirmation(t *testing.T) {
	r, _ := setupD(t)
	ctx := context.Background()
	r.build(t, "aaa")
	r.build(t, "bbb")
	_ = r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 2003, Perms: admin.Perms{ViewStats: true}}, owner)

	r.say(2003, "/bulk delete-all")
	if !strings.Contains(r.tg.last().text, "نمی‌شناسم") {
		t.Fatalf("a stats-only admin must see an unknown command: %q", r.tg.last().text)
	}
	r.say(owner, "/bulk delete-all")
	if !strings.Contains(r.tg.last().text, "DELETE 2") {
		t.Fatalf("the phrase carries the count: %q", r.tg.last().text)
	}
	r.say(owner, "yes")
	if !strings.Contains(r.tg.last().text, "چیزی انجام نشد") {
		t.Fatalf("%q", r.tg.last().text)
	}
	if n, _ := r.st.CountCodes(ctx); n != 2 {
		t.Fatal("a wrong confirmation deleted codes")
	}
	// Protect and auto-delete, typed.
	r.say(owner, "/bulk protect on")
	r.say(owner, "protect 2")
	c, _ := r.st.CodeBySlug(ctx, "aaa")
	if !c.ProtectContent {
		t.Fatalf("protect not applied: %+v", c)
	}
	r.say(owner, "/bulk autodel 5")
	r.say(owner, "AUTODELETE 2")
	c, _ = r.st.CodeBySlug(ctx, "bbb")
	if c.Gates.AutoDeleteAfter != 5*time.Second {
		t.Fatalf("autodelete: %v", c.Gates.AutoDeleteAfter)
	}
	// A code added between the prompt and the answer changes the number: refused.
	r.say(owner, "/bulk delete-all")
	r.build(t, "ccc")
	r.say(owner, "DELETE 2")
	if n, _ := r.st.CountCodes(ctx); n != 3 {
		t.Fatalf("a stale confirmation deleted %d codes", 3-n)
	}
	r.say(owner, "/bulk delete-all")
	r.say(owner, "delete 3")
	if n, _ := r.st.CountCodes(ctx); n != 0 {
		t.Fatalf("left %d", n)
	}
	var actions []string
	for _, a := range mustAudit(t, r) {
		actions = append(actions, a.Action)
		if a.Action == "bulk.autodelete" && !strings.Contains(a.Detail, "seconds=5") {
			t.Fatalf("auto-delete audit detail: %q", a.Detail)
		}
	}
	want := "bulk.delete_all bulk.autodelete bulk.protect"
	if strings.Join(actions, " ") != want {
		t.Fatalf("audit %v, want %s", actions, want)
	}
}

func TestResetDownloadsGivesTheLimitBackAndKeepsHistory(t *testing.T) {
	r, _ := setupD(t)
	r.build(t, "free1")
	r.say(owner, "/limit free1 1")
	r.say(user, "free1")
	r.tg.reset()
	r.say(user, "free1")
	if len(r.tg.files()) != 0 {
		t.Fatal("the limit should hold")
	}
	r.say(owner, "/resetdl 42 free1")
	if !strings.Contains(r.tg.last().text, "صفر شد") {
		t.Fatalf("%q", r.tg.last().text)
	}
	r.say(user, "free1")
	if len(r.tg.files()) != 1 {
		t.Fatal("limit not given back")
	}
	c, _ := r.st.CodeBySlug(context.Background(), "free1")
	if n, _ := r.st.DeliveryCount(context.Background(), c.ID); n != 2 {
		t.Fatalf("history must stay: %d", n)
	}
	// Everybody, typed.
	r.say(owner, "/resetdl all")
	if !strings.Contains(r.tg.last().text, "RESET 1") {
		t.Fatalf("%q", r.tg.last().text)
	}
	r.say(owner, "RESET 1")
	rows := mustAudit(t, r)
	if len(rows) != 2 || rows[0].Action != "bulk.reset_downloads" || rows[1].Action != "downloads.reset_user" {
		t.Fatalf("audit %+v", rows)
	}
	// Only manage_users may reset.
	_ = r.st.SaveAdmin(context.Background(), admin.Admin{TelegramID: 2001, Perms: admin.Perms{ManageCodes: true}}, owner)
	r.say(2001, "/resetdl 42")
	if !strings.Contains(r.tg.last().text, "نمی‌شناسم") {
		t.Fatalf("%q", r.tg.last().text)
	}
}
