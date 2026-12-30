package bot_test

import (
	"context"
	"html"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Package C, the user's side: the home, the help, every delivery message and
// the browse screens. Each flow below drives the bot as a user would and the
// shared harness then checks every message it made (valid HTML, the guide's
// shape) and writes it into docs/bot-screens.md.
//
// The setup (a code, a lock, a password) is made first and the fake is then
// emptied, so a flow's screens are only what the user and the owner saw next.

const secC = "C سمت کاربر"

// seedCode stores a code with one document, without going through the admin
// commands (those are other packages' screens).
func (r *rig) seedCode(t *testing.T, slug, title string, mut func(*code.Code)) code.Code {
	t.Helper()
	c, err := code.New(code.ID("c_t_"+slug), code.Slug(slug), orDefault(title, "فایل آزمایشی"), owner, r.now)
	if err != nil {
		t.Fatal(err)
	}
	c.Items = []code.Item{{Position: 0, Kind: code.KindDocument, FileID: "F-" + slug, FileUniqueID: "U-" + slug, TokenFingerprint: fp}}
	if mut != nil {
		mut(&c)
	}
	if err := r.st.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	return c
}

// cleanLocks empties the tables other packages' tests leave behind (link
// locks, memberships), which would add an «optional» message to a delivery.
func (r *rig) cleanLocks(t *testing.T) {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), os.Getenv("UPLOADER_TEST_OWNER_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	_, _ = conn.Exec(context.Background(), `select set_config('uploader.instance', 'inst_bot', false)`)
	if _, err := conn.Exec(context.Background(), `delete from instance_locks; delete from memberships`); err != nil {
		t.Fatal(err)
	}
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// lockChat registers a renter's chat (title and link) the way /setlock does.
func (r *rig) lockChat(t *testing.T, chat int64, title, url string) {
	t.Helper()
	r.set(t, map[string]string{"lock." + itoa(chat): title + "\n" + url})
}

func init() {
	nav := uitest.Opts{NavExempt: true} // user screens end in their own action, not «بازگشت»

	RegisterFlow(Flow{Section: secC, Name: "خانه", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.Say(user, "/start")
		h.set(t, map[string]string{"start.buttons": "کانال ما|https://t.me/mychannel"})
		h.Say(user, "/start")
	}})

	RegisterFlow(Flow{Section: secC, Name: "راهنمای کاربر", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.Press(user, "u:h")
	}})

	RegisterFlow(Flow{Section: secC, Name: "قفل عضویت", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.lockChat(t, -100, "کانال خبر", "https://t.me/mychannel")
		h.lockChat(t, -200, "گروه دوستان", "https://t.me/mygroup")
		h.seedCode(t, "abc", "", func(c *code.Code) { c.Gates.RequireMembership = []int64{-100, -200} })
		h.tg.reset()
		h.Say(user, "abc")
		h.Press(user, "check:abc") // not a member yet: the same screen again
		h.tg.members[-100] = map[int64]string{user: "member"}
		h.tg.members[-200] = map[int64]string{user: "member"}
		h.Press(user, "check:abc") // now the files
	}})

	RegisterFlow(Flow{Section: secC, Name: "رمز", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.seedCode(t, "abc", "", nil)
		h.Say(owner, "/password abc 1234")
		h.tg.reset()
		h.Say(user, "abc")  // S41: ask
		h.Say(user, "0000") // S41b: wrong
		h.Say(user, "0000")
		h.Say(user, "0000")
		h.Say(user, "0000") // S41c: locked
		h.Say(user, "abc")  // still locked
	}})

	RegisterFlow(Flow{Section: secC, Name: "رمز؛ لغو", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.seedCode(t, "abc", "", nil)
		h.Say(owner, "/password abc 1234")
		h.tg.reset()
		h.Say(user, "abc")
		h.Press(user, "u:x")
	}})

	RegisterFlow(Flow{Section: secC, Name: "کد پیدا نشد", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.Say(user, "nothing-here") // S46 with the search button
		h.Say(user, "نامعتبر!")     // a code with signs it cannot have
		h.set(t, map[string]string{"menu.search.on": "0"})
		h.Say(user, "nothing-here") // search off: no button
	}})

	RegisterFlow(Flow{Section: secC, Name: "منقضی و ظرفیت", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.seedCode(t, "old", "", func(c *code.Code) { c.Gates.ExpiresAt = h.now.Add(time.Hour) })
		h.seedCode(t, "full", "", func(c *code.Code) { c.Gates.MaxTotalDeliveries = 1 })
		h.tg.reset()
		h.now = h.now.Add(2 * time.Hour)
		h.Say(user, "old") // S43 with support
		h.Say(42, "full")  // takes the only place
		h.Say(77, "full")  // S44
		h.set(t, map[string]string{"menu.support.on": "0"})
		h.Say(78, "full") // no support button
	}})

	RegisterFlow(Flow{Section: secC, Name: "سقف کاربر و غیرفعال", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.seedCode(t, "once", "", func(c *code.Code) { c.Gates.MaxDownloadsPerUser = 1 })
		h.seedCode(t, "off", "", func(c *code.Code) { c.Enabled = false })
		h.tg.reset()
		h.Say(user, "once")
		h.Say(user, "once") // S44b
		h.Say(user, "off")  // S47
	}})

	RegisterFlow(Flow{Section: secC, Name: "هشدار حذف خودکار", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.seedCode(t, "gone", "", func(c *code.Code) { c.Gates.AutoDeleteAfter = time.Minute })
		h.tg.reset()
		h.Say(user, "gone") // S45
	}})

	RegisterFlow(Flow{Section: secC, Name: "جستجو", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.seedCode(t, "movie1", "فیلم تعطیلات", nil)
		h.tg.reset()
		h.Press(user, "u:s") // S32u: the prompt
		h.Say(user, "ف")     // too short: asked again
		h.Say(user, "تعطیلات")
		h.Press(user, "u:s")
		h.Say(user, "هیچی") // nothing found
	}})

	RegisterFlow(Flow{Section: secC, Name: "فهرست‌ها", Opts: nav, Run: func(t *testing.T, h *Harness) {
		h.cleanLocks(t)
		h.seedCode(t, "movie1", "فیلم تعطیلات", nil)
		h.set(t, map[string]string{"menu.newest.on": "1", "menu.popular.on": "1"})
		h.tg.reset()
		h.Press(user, "u:n")
		h.Press(user, "u:p") // nothing delivered yet: empty
	}})
}

// ── tests that are not screens ─────────────────────────────────────────────

func TestTheUserHomeIsTheWelcomeUnderATitle(t *testing.T) {
	r := setup(t)
	r.say(user, "/start")
	want := "<b>👋 سلام!</b>\n\nبه ربات خوش آمدید. کدِ فایل را بفرستید تا همین‌جا بگیرید."
	if got := r.tg.last().text; got != want {
		t.Fatalf("default welcome = %q", got)
	}
	// The renter's own welcome is sent as they wrote it (HTML allowed), with no title added.
	r.set(t, map[string]string{"welcome": "به <b>فروشگاه</b> ما خوش آمدید"})
	r.say(user, "/start")
	if got := r.tg.last().text; got != "به <b>فروشگاه</b> ما خوش آمدید" {
		t.Fatalf("custom welcome = %q", got)
	}
}

func TestTheHelpIsTheThreeStepsUnderATitleOrTheRentersText(t *testing.T) {
	r := setup(t)
	r.press(user, "u:h")
	if got := r.tg.last().text; !strings.HasPrefix(got, "<b>❓ راهنما</b>\n\n1. ") || strings.Count(got, "\n") != 4 {
		t.Fatalf("help = %q", got)
	}
	r.say(user, "/help")
	if got := r.shown(); !strings.HasPrefix(got, "<b>❓ راهنما</b>") {
		t.Fatalf("/help = %q", got)
	}
	r.set(t, map[string]string{texts.KeyHelp: "فقط کد را بفرستید <b>"})
	r.press(user, "u:h")
	if got := r.tg.last().text; got != "فقط کد را بفرستید &lt;b&gt;" {
		t.Fatalf("custom help = %q", got)
	}
}

// The renter's wording is what the user sees: escaped, as written, with no
// title and no icon added, for every delivery message. And nothing here ever
// writes a stored override (the migration rule of spec section 7).
func TestDeliveryMessagesShowTheRentersWordsAndNeverTouchThem(t *testing.T) {
	r := setup(t)
	r.cleanLocks(t)
	ctx := context.Background()
	custom := map[string]string{}
	for _, k := range []string{texts.KeyNotFound, texts.KeyBadCode, texts.KeyNotMember, texts.KeyPassword, texts.KeyWrongPassword,
		texts.KeyLocked, texts.KeyLimit, texts.KeyExpired, texts.KeyUnavailable, texts.KeyCapReached, texts.KeySearchPrompt, texts.KeySearchEmpty} {
		custom[k] = "متن من برای " + k + " <b>"
	}
	custom[texts.KeyLocked] = "صبر کنید: {time}"
	r.set(t, custom)
	r.lockChat(t, -100, "کانال", "https://t.me/mychannel")
	r.seedCode(t, "lock1", "", func(c *code.Code) { c.Gates.RequireMembership = []int64{-100} })
	r.seedCode(t, "pw1", "", nil)
	r.seedCode(t, "lim1", "", func(c *code.Code) { c.Gates.MaxDownloadsPerUser = 1 })
	r.seedCode(t, "exp1", "", func(c *code.Code) { c.Gates.ExpiresAt = r.now.Add(-time.Hour) })
	r.seedCode(t, "off1", "", func(c *code.Code) { c.Enabled = false })
	r.seedCode(t, "cap1", "", func(c *code.Code) { c.Gates.MaxTotalDeliveries = 1 })
	r.say(owner, "/password pw1 1234")

	before := map[string]string{}
	for k := range custom {
		v, _ := r.st.Setting(ctx, k)
		before[k] = v
	}

	want := func(key string) string { return html.EscapeString(custom[key]) }
	check := func(label, key string) {
		t.Helper()
		got := r.tg.last().text
		got = strings.TrimPrefix(got, "[edit] ")
		if got != want(key) {
			t.Errorf("%s: got %q, want the renter's %q", label, got, want(key))
		}
	}
	r.say(user, "nothing-here")
	check("not found", texts.KeyNotFound)
	r.say(user, "bad code!")
	check("bad code", texts.KeyBadCode)
	r.say(user, "lock1")
	check("join", texts.KeyNotMember)
	r.say(user, "pw1")
	check("password", texts.KeyPassword)
	r.say(user, "0000")
	check("wrong password", texts.KeyWrongPassword)
	r.say(user, "0000")
	r.say(user, "0000")
	r.say(user, "0000")
	if got := r.tg.last().text; !strings.HasPrefix(got, "صبر کنید: ") || strings.Contains(got, "{time}") {
		t.Errorf("locked = %q", got)
	}
	r.say(user, "lim1")
	r.say(user, "lim1")
	check("limit", texts.KeyLimit)
	r.say(user, "exp1")
	check("expired", texts.KeyExpired)
	r.say(user, "off1")
	check("unavailable", texts.KeyUnavailable)
	r.say(user, "cap1")
	r.say(77, "cap1")
	check("cap", texts.KeyCapReached)
	r.press(user, "u:s")
	check("search prompt", texts.KeySearchPrompt)
	r.say(user, "هیچ چیز")
	check("search empty", texts.KeySearchEmpty)

	for k, was := range before {
		if now, _ := r.st.Setting(ctx, k); now != was {
			t.Errorf("%s: the stored override changed from %q to %q", k, was, now)
		}
	}
}

// With no override every delivery message is its default under a bold title
// built from the same string the editor shows.
func TestDefaultDeliveryMessagesAreTitled(t *testing.T) {
	r := setup(t)
	r.cleanLocks(t)
	r.seedCode(t, "exp1", "", func(c *code.Code) { c.Gates.ExpiresAt = r.now.Add(-time.Hour) })
	r.say(user, "exp1")
	if got, want := r.tg.last().text, "<b>⌛ مهلتِ این کد تمام شده</b>\n\nاز ادمین لینکِ تازه بخواهید."; got != want {
		t.Fatalf("expired = %q", got)
	}
	r.say(user, "nothing-here")
	if got := r.tg.last().text; !strings.HasPrefix(got, "<b>⚠️ کدی با این نام پیدا نشد</b>") {
		t.Fatalf("not found = %q", got)
	}
	if kb := r.tg.last().kb; kb == nil || kb.InlineKeyboard[0][0].CallbackData != "u:s" {
		t.Fatalf("not found should offer the search: %+v", kb)
	}
}

func TestPressingCancelOnAPasswordPromptDropsTheQuestion(t *testing.T) {
	r := setup(t)
	r.seedCode(t, "pw1", "", nil)
	r.say(owner, "/password pw1 1234")
	r.say(user, "pw1")
	if !r.bot.HasPending(context.Background(), user) {
		t.Fatal("the password question should be pending")
	}
	r.press(user, "u:x")
	if r.bot.HasPending(context.Background(), user) {
		t.Fatal("cancel should drop the pending password")
	}
	if got := r.tg.last().text; !strings.Contains(got, "انصراف داده شد") {
		t.Fatalf("cancel text = %q", got)
	}
	r.tg.reset()
	r.say(user, "1234") // an ordinary message again: it is a code, not an answer
	if len(r.tg.files()) != 0 {
		t.Fatal("the password must not unlock the file after cancel")
	}
}

// failingFiles is a Telegram whose file sends fail, to see the retry offer.
type failingFiles struct{ *fakeTG }

func (f failingFiles) SendFile(context.Context, int64, string, string, string) (tg.Message, error) {
	return tg.Message{}, &tg.APIError{Code: 400, Description: "Bad Request: wrong file identifier"}
}

func TestAFailedSendOffersToTryAgain(t *testing.T) {
	r := setup(t)
	r.seedCode(t, "abc", "", nil)
	b, err := bot.New(failingFiles{r.tg}, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	r.say(user, "abc")
	last := r.tg.last()
	if !strings.Contains(last.text, "فایل ارسال نشد") || last.kb == nil || last.kb.InlineKeyboard[0][0].CallbackData != "dl:abc" {
		t.Fatalf("send failed screen: %+v", last)
	}
}

func TestEveryEditableTextIsServedFromItsKey(t *testing.T) {
	// The bot's constants are the texts package's defaults: they cannot drift.
	for _, it := range texts.All() {
		if it.Kind != texts.KindText || it.Direct {
			continue
		}
		if k, ok := texts.KeyForDefault(it.Default); !ok || k != it.Key {
			t.Errorf("%s: its default does not map back to it", it.Key)
		}
	}
}

func TestPressingJoinedWhileStillOutsideAnswersWithAToast(t *testing.T) {
	r := setup(t)
	r.cleanLocks(t)
	r.lockChat(t, -100, "کانال خبر", "https://t.me/mychannel")
	r.seedCode(t, "abc", "", func(c *code.Code) { c.Gates.RequireMembership = []int64{-100} })
	r.say(user, "abc")
	r.tg.answers = nil
	r.press(user, "check:abc")
	if len(r.tg.answers) != 1 || r.tg.answers[0].text != "هنوز عضو نشده‌اید؛ اول عضو کانال شوید." {
		t.Fatalf("answers = %+v", r.tg.answers)
	}
	// once inside, the press is answered silently and the files go
	r.tg.members[-100] = map[int64]string{user: "member"}
	r.tg.answers = nil
	r.press(user, "check:abc")
	if len(r.tg.answers) != 1 || r.tg.answers[0].text != "" || len(r.tg.files()) != 1 {
		t.Fatalf("answers = %+v files = %v", r.tg.answers, r.tg.files())
	}
}
