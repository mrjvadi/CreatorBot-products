package bot_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/postimport"
)

func sorted(in []string) []string { slices.Sort(in); return in }

func TestOnlyAnAdminOfTheChannelMayImportFromIt(t *testing.T) {
	for name, tc := range map[string]struct {
		arrange func(r *intakeRig)
		says    string
	}{
		"the person is not an admin of the channel": {func(r *intakeRig) { r.tg.members[channel] = nil }, "شما ادمینِ این کانال نیستید"},
		"the person is only a member":               {func(r *intakeRig) { r.tg.members[channel][owner] = "member" }, "شما ادمینِ این کانال نیستید"},
		"the bot is not an admin":                   {func(r *intakeRig) { r.tg.demoted[channel] = true }, "ربات ادمینِ این کانال نیست"},
		"membership cannot be read":                 {func(r *intakeRig) { r.tg.blind[channel] = true }, "ربات ادمینِ این کانال نیست"},
		"the chat is a group":                       {func(r *intakeRig) { r.tg.chat.Type = "supergroup" }, "این چت کانال نیست"},
		"the content is protected":                  {func(r *intakeRig) { r.tg.chat.HasProtectedContent = true }, "محافظت‌شده"},
	} {
		t.Run(name, func(t *testing.T) {
			r := intakeSetup(t)
			r.tg.posts[1] = doc("A", "a.mkv")
			tc.arrange(r)
			r.ask(t, 1, 1, "each")
			if _, err := r.st.LatestImport(context.Background()); err == nil {
				t.Fatal("a job was created")
			}
			if !strings.Contains(r.tg.fakeTG.joined(), tc.says) || len(r.tg.forwarded) != 0 {
				t.Fatalf("forwarded %d, said:\n%s", len(r.tg.forwarded), r.tg.fakeTG.joined())
			}
		})
	}
}

// A job made by the panel names a channel nobody has checked yet.
func TestTheRunnerChecksTheRightsBeforeReadingAnything(t *testing.T) {
	r := intakeSetup(t)
	r.tg.posts[1] = doc("A", "a.mkv")
	if err := r.st.SaveAdmin(context.Background(), admin.Admin{TelegramID: 55, Perms: admin.Perms{ManageCodes: true}}, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.CreateImport(context.Background(), postimport.Job{UserID: 55, Source: chanName, First: 1, Last: 1, Mode: postimport.ModeEach}); err != nil {
		t.Fatal(err)
	}
	r.drive(t)
	state, _, _, _, _, reason := r.job(t)
	if state != "failed" || reason != "user_not_admin" || len(r.tg.forwarded) != 0 {
		t.Fatalf("%s %s, forwarded %d", state, reason, len(r.tg.forwarded))
	}
	if last := r.tg.last(); last.chat != 55 || !strings.Contains(last.text, "وارد کردن انجام نشد") {
		t.Fatalf("report: %+v", last)
	}
}

func theRange(r *intakeRig) {
	captioned := doc("D1", "d1.mkv")
	captioned.Caption = "قسمت اول"
	captioned.CaptionEntities = []tg.MessageEntity{{Type: "bold", Offset: 0, Length: 4}}
	r.tg.posts[10] = captioned
	r.tg.posts[11] = tg.Message{Text: "یک متن بدون فایل"}
	// 12 was deleted; 13 is a service message
	r.tg.errs[13] = []error{&tg.APIError{Code: 400, Description: "Bad Request: the message can't be forwarded"}}
	r.tg.posts[13] = tg.Message{}
	r.tg.posts[14] = photo("P1", 700)
	r.tg.posts[15] = photo("P2", 700)
	r.tg.posts[16] = doc("D2", "d2.mkv")
}

func TestARangeBecomesOneCodePerPostAndAnAlbumIsOnePost(t *testing.T) {
	r := intakeSetup(t)
	theRange(r)
	r.ask(t, 10, 16, "each")
	r.drive(t)

	state, found, skipped, failed, codes, _ := r.job(t)
	if state != "done" || found != 4 || skipped != 3 || failed != 0 || codes != 3 {
		t.Fatalf("%s found=%d skipped=%d failed=%d codes=%d", state, found, skipped, failed, codes)
	}
	if got := sorted(r.codes(t)); !slices.Equal(got, []string{"D1", "D2", "P1+P2"}) {
		t.Fatalf("codes: %v", got)
	}
	it := r.codeWithFile(t, "D1").Items[0]
	if it.Caption != "قسمت اول" || len(it.CaptionEntities) != 1 || it.CaptionEntities[0].Type != "bold" {
		t.Fatalf("caption and formatting: %+v", it)
	}
	// Every forward into the admin's chat is removed again.
	for _, f := range r.tg.forwarded {
		if f.target != owner || !slices.Contains(r.tg.deleted, f.sent) {
			t.Fatalf("a forwarded post was left in the chat: %+v", f)
		}
	}
	report := r.tg.last().text
	for _, want := range []string{"وارد شد: 4", "رد شده: 3", "ناموفق: 0", "کد ساخته‌شده: 3", "https://t.me/mybot?start="} {
		if !strings.Contains(report, want) {
			t.Fatalf("report lacks %q:\n%s", want, report)
		}
	}
}

func TestWithAStorageChannelTheForwardIsTheStorageCopy(t *testing.T) {
	r := intakeSetup(t)
	theRange(r)
	if err := r.st.SetStorageChat(context.Background(), storageCh); err != nil {
		t.Fatal(err)
	}
	r.ask(t, 10, 16, "one")
	r.drive(t)

	if got := r.codes(t); !slices.Equal(got, []string{"D1+P1+P2+D2"}) {
		t.Fatalf("codes: %v", got)
	}
	items := r.codeWithFile(t, "D1").Items
	for i, source := range []int64{10, 14, 15, 16} {
		at := slices.IndexFunc(r.tg.forwarded, func(f forwardedPost) bool { return f.source == source })
		f := r.tg.forwarded[at]
		if f.target != storageCh || items[i].Storage.ChatID != storageCh || items[i].Storage.MessageID != f.sent {
			t.Fatalf("item %d: %+v forwarded %+v", i, items[i].Storage, f)
		}
		if slices.Contains(r.tg.deleted, f.sent) {
			t.Fatalf("the storage copy of post %d was removed", source)
		}
	}
	// A post without a file leaves nothing in the channel.
	at := slices.IndexFunc(r.tg.forwarded, func(f forwardedPost) bool { return f.source == 11 })
	if !slices.Contains(r.tg.deleted, r.tg.forwarded[at].sent) {
		t.Fatal("the text post stayed in the storage channel")
	}
}

func TestARestartInTheMiddleImportsNothingTwice(t *testing.T) {
	for _, stopAfter := range []int{1, 3, 6, 8} {
		r := intakeSetup(t)
		theRange(r)
		r.ask(t, 10, 16, "each")
		for range stopAfter {
			r.tick()
			r.wait(5 * time.Second)
		}
		r.restart(t)
		r.drive(t)
		if got := sorted(r.codes(t)); !slices.Equal(got, []string{"D1", "D2", "P1+P2"}) {
			t.Fatalf("restart after %d steps: %v", stopAfter, got)
		}
		seen := map[int64]int{}
		for _, f := range r.tg.forwarded {
			seen[f.source]++
		}
		for id, n := range seen {
			if n != 1 {
				t.Fatalf("restart after %d steps: post %d was read %d times", stopAfter, id, n)
			}
		}
	}
}

func TestTooManyRequestsWaitsAsLongAsTelegramSays(t *testing.T) {
	r := intakeSetup(t)
	r.tg.posts[1], r.tg.posts[2] = doc("A", "a.mkv"), doc("B", "b.mkv")
	r.tg.errs[2] = []error{&tg.APIError{Code: 429, RetryAfter: 40 * time.Second}}
	r.ask(t, 1, 2, "each")
	r.tick() // check
	r.tick() // post 1
	r.wait(2 * time.Second)
	r.tick() // post 2: 429
	r.wait(39 * time.Second)
	r.tick()
	if len(r.tg.forwarded) != 1 {
		t.Fatalf("asked again too early: %+v", r.tg.forwarded)
	}
	r.wait(2 * time.Second)
	r.tick()
	if len(r.tg.forwarded) != 2 {
		t.Fatalf("did not continue: %+v", r.tg.forwarded)
	}
	r.drive(t)
	if _, found, skipped, failed, _, _ := r.job(t); found != 2 || skipped != 0 || failed != 0 {
		t.Fatalf("found=%d skipped=%d failed=%d", found, skipped, failed)
	}
}

func TestPostsAreReadAtTelegramsPace(t *testing.T) {
	r := intakeSetup(t)
	r.tg.posts[1], r.tg.posts[2] = doc("A", "a.mkv"), doc("B", "b.mkv")
	r.ask(t, 1, 2, "each")
	r.tick()
	for range 5 {
		r.tick()
	}
	if len(r.tg.forwarded) != 1 {
		t.Fatalf("%d forwards in the same second", len(r.tg.forwarded))
	}
}

func TestAPostThatKeepsFailingIsCountedAndTheRestGoesOn(t *testing.T) {
	r := intakeSetup(t)
	r.tg.posts[1], r.tg.posts[2], r.tg.posts[3] = doc("A", "a.mkv"), doc("B", "b.mkv"), doc("C", "c.mkv")
	r.tg.errs[2] = []error{&tg.APIError{Code: 400, Description: "Bad Request: something odd"}}
	for range 20 {
		r.tg.errs[3] = append(r.tg.errs[3], tg.ErrNetwork)
	}
	r.ask(t, 1, 3, "each")
	for range 200 {
		r.tick()
		r.wait(2 * time.Minute)
	}
	if state, found, _, failed, codes, _ := r.job(t); state != "done" || found != 1 || failed != 2 || codes != 1 {
		t.Fatalf("%s found=%d failed=%d codes=%d", state, found, failed, codes)
	}
}

func TestCancelStopsTheJobAndMakesNothing(t *testing.T) {
	r := intakeSetup(t)
	theRange(r)
	r.ask(t, 10, 16, "each")
	r.tick()
	r.tick()
	j, err := r.st.LatestImport(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// One job at a time.
	r.ask(t, 10, 16, "one")
	if !strings.Contains(r.tg.fakeTG.joined(), "یک ورود در حال اجراست") {
		t.Fatal("a second job was not refused")
	}
	r.press(owner, "im:x:"+itoa64(j.ID))
	reads := len(r.tg.forwarded)
	r.drive(t)
	if state, _, _, _, _, _ := r.job(t); state != "cancelled" || len(r.tg.forwarded) != reads || len(r.codes(t)) != 0 {
		t.Fatalf("%s reads %d→%d codes %v", state, reads, len(r.tg.forwarded), r.codes(t))
	}
	if !strings.Contains(r.tg.last().text, "وارد کردن لغو شد") {
		t.Fatalf("report: %s", r.tg.last().text)
	}
}

func TestAnAlbumAtTheEndOfTheRangeIsNotCut(t *testing.T) {
	r := intakeSetup(t)
	r.tg.posts[1] = doc("A", "a.mkv")
	r.tg.posts[2], r.tg.posts[3], r.tg.posts[4] = photo("P1", 900), photo("P2", 900), photo("P3", 900)
	r.tg.posts[5] = photo("NEXT", 950)
	r.ask(t, 1, 2, "each") // the link of an album names its first post
	r.drive(t)
	if got := sorted(r.codes(t)); !slices.Equal(got, []string{"A", "P1+P2+P3"}) {
		t.Fatalf("codes: %v", got)
	}
	if _, found, skipped, _, _, _ := r.job(t); found != 4 || skipped != 0 {
		t.Fatalf("found=%d skipped=%d", found, skipped)
	}
}
