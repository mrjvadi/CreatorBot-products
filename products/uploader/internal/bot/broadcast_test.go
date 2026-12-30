package bot_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// RunOneBroadcast is exported for tests through export_test.go.

func TestUsersAreRecordedAndBroadcastReachesThem(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.build(t, "abc")

	// Three users talk to the bot; one of them has since blocked it.
	for _, u := range []int64{501, 502, 503} {
		r.say(u, "abc")
	}
	r.tg.blocked[503] = true
	r.tg.reset()

	// Three users plus the owner, who talked to the bot to build the code.
	st, err := r.st.UserStats(ctx)
	if err != nil || st.Total != 4 {
		t.Fatalf("users recorded: %+v %v", st, err)
	}

	// A stranger cannot broadcast; the owner can.
	r.say(501, "/broadcast hi")
	if got := r.tg.last().text; !strings.Contains(got, "نمی‌شناسم") {
		t.Fatalf("stranger: %q", got)
	}
	r.say(owner, "/broadcast   ")
	if got := r.tg.last().text; !strings.HasPrefix(got, "<b>📣 پیام همگانی</b>") { // no text: the page opens
		t.Fatalf("empty: %q", got)
	}
	r.say(owner, "/broadcast سلام به همه")
	if got := r.tg.last().text; !strings.Contains(got, "در صف") {
		t.Fatalf("queued: %q", got)
	}
	r.tg.reset()

	r.bot.RunOneBroadcast(ctx)

	var got []int64
	for _, s := range r.tg.out {
		if s.text == "سلام به همه" {
			got = append(got, s.chat)
		}
	}
	// 501 and 502 got it; 503 is blocked and counted as such; the owner is a
	// user too (they talked to the bot) and gets it as well.
	if len(got) != 3 {
		t.Fatalf("sent to %v", got)
	}
	list, _ := r.st.Broadcasts(ctx, 10)
	if len(list) != 1 || list[0].Status != store.BroadcastDone || list[0].Sent != 3 || list[0].Blocked != 1 || list[0].Total != 4 {
		t.Fatalf("broadcast row: %+v", list)
	}
	st, _ = r.st.UserStats(ctx)
	if st.Blocked != 1 {
		t.Fatalf("503 should be marked blocked: %+v", st)
	}

	// /stats reads the same numbers.
	r.say(owner, "/stats")
	if got := r.tg.last().text; !strings.Contains(got, "کاربران: 4") {
		t.Fatalf("stats: %q", got)
	}
}

func TestBroadcastResumesFromCursorAndHonoursCancel(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	for _, u := range []int64{601, 602, 603} {
		r.say(u, "hello")
	}
	bc, err := r.st.CreateBroadcast(ctx, store.Broadcast{Text: "part", CreatedBy: owner, AutoDeleteAfter: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	// Pretend a previous run sent to 601 and 602 and then died.
	previousRun(t, r.st, bc.ID, 2)
	r.tg.reset()
	r.bot.RunOneBroadcast(ctx)
	var chats []int64
	for _, s := range r.tg.out {
		chats = append(chats, s.chat)
	}
	// Only who is after the cursor: 603. (The owner never talked to the bot
	// in this test, so they are not a user.)
	if len(chats) != 1 || chats[0] != 603 {
		t.Fatalf("resumed sends: %v", chats)
	}
	got, _ := r.st.Broadcast(ctx, bc.ID)
	if got.Status != store.BroadcastDone || got.Sent != 3 {
		t.Fatalf("after resume: %+v", got)
	}

	// Auto-delete: the messages were recorded and are deleted when due.
	if p, _ := r.st.PendingBroadcastDeletes(ctx, 10); len(p) != 0 {
		t.Fatalf("nothing is due yet: %+v", p)
	}

	// A cancelled broadcast is not picked up.
	bc2, _ := r.st.CreateBroadcast(ctx, store.Broadcast{Text: "never", CreatedBy: owner})
	if err := r.st.CancelBroadcast(ctx, bc2.ID); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.bot.RunOneBroadcast(ctx)
	if len(r.tg.out) != 0 {
		t.Fatalf("cancelled broadcast was sent: %+v", r.tg.out)
	}
}

func TestBansPauseAndDirectMessage(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.build(t, "abc")
	r.say(701, "abc") // a user who got the file
	r.tg.reset()

	// Ban: refused for the owner, works for a user, and the user is told once.
	r.say(owner, "/ban") // no argument: the users screen, not a usage line (spec section 5)
	if got := r.tg.last().text; !strings.HasPrefix(got, "<b>👥 کاربران</b>") {
		t.Fatalf("users screen: %q", got)
	}
	r.say(owner, "/ban "+itoa(owner)+" no")
	if got := r.tg.last().text; !strings.Contains(got, "ادمین") {
		t.Fatalf("banning the owner: %q", got)
	}
	r.say(owner, "/ban 701 spam")
	if got := r.tg.last().text; !strings.Contains(got, "مسدود شد") {
		t.Fatalf("ban: %q", got)
	}
	r.tg.reset()
	r.say(701, "abc")
	if got := r.tg.last().text; got != "⛔ دسترسی شما به این ربات مسدود شده است." {
		t.Fatalf("banned user answer: %q", got)
	}
	if files := r.tg.files(); len(files) != 0 {
		t.Fatalf("banned user got files: %v", files)
	}
	u, _ := r.st.User(ctx, 701)
	if !u.Banned() || u.BanReason != "spam" || u.BannedBy != owner {
		t.Fatalf("ban row: %+v", u)
	}
	r.say(owner, "/unban 701")
	r.say(owner, "/unban 701")
	if got := r.tg.last().text; !strings.Contains(got, "مسدود نبود") {
		t.Fatalf("second unban: %q", got)
	}
	r.tg.reset()
	r.say(701, "abc")
	if files := r.tg.files(); len(files) != 1 {
		t.Fatalf("unbanned user should get the file: %v", files)
	}

	// Pause: users are refused, admins are not.
	r.say(owner, "/pause")
	r.tg.reset()
	r.say(701, "abc")
	if got := r.tg.last().text; !strings.Contains(got, "خاموش") {
		t.Fatalf("paused answer: %q", got)
	}
	r.say(owner, "/stats")
	if got := r.tg.last().text; !strings.Contains(got, "کاربران") {
		t.Fatalf("admin during pause: %q", got)
	}
	r.say(owner, "/resume")
	r.tg.reset()
	r.say(701, "abc")
	if files := r.tg.files(); len(files) != 1 {
		t.Fatal("after resume the user should be served")
	}

	// Direct message.
	r.tg.reset()
	r.say(owner, "/msg 701 سلام تو")
	var got []sent
	for _, s := range r.tg.out {
		if s.chat == 701 {
			got = append(got, s)
		}
	}
	if len(got) != 1 || got[0].text != "سلام تو" {
		t.Fatalf("direct message: %+v", got)
	}
	r.tg.blocked[701] = true
	r.say(owner, "/msg 701 x")
	if got := r.tg.last().text; !strings.Contains(got, "مسدود کرده") {
		t.Fatalf("message to a blocker: %q", got)
	}
	if st, _ := r.st.UserStats(ctx); st.Blocked != 1 {
		t.Fatal("the failed send should mark the user blocked")
	}

	// A user without the permission gets the unknown-command answer.
	if err := r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 702, Perms: admin.Perms{ManageCodes: true}}, owner); err != nil {
		t.Fatal(err)
	}
	r.say(702, "/ban 701")
	if got := r.tg.last().text; !strings.Contains(got, "نمی‌شناسم") {
		t.Fatalf("no permission: %q", got)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
