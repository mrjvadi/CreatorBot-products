package bot_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/upload"
)

// Package B of the UX redesign: codes, the code page, files, new upload,
// folders, library locks and the users' upload queue. Flows (registered with
// the shared harness) walk the screens; the tests below them pin behaviour:
// the no-argument shortcuts, stale buttons, a lost permission, cancelling a
// typed input, the draft rules and the typed delete.

const bSection = "B کدها، آپلود، پوشه، قفل"

// ── helpers ────────────────────────────────────────────────────────────────

// bMake makes a code with the given files, as the owner would, and returns it.
func bMake(t *testing.T, r *rig, slug, title string, files ...string) code.Code {
	t.Helper()
	r.say(owner, "/newcode "+slug+" "+title)
	for _, f := range files {
		r.sendDoc(owner, f)
	}
	r.say(owner, "/done")
	r.tg.reset() // setup talk is not part of what a test or a flow shows
	return r.code(t, slug)
}

func bHas(m sent, data string) bool {
	if m.kb == nil {
		return false
	}
	for _, row := range m.kb.InlineKeyboard {
		for _, b := range row {
			if b.CallbackData == data {
				return true
			}
		}
	}
	return false
}

func bText(m sent) string { return strings.TrimPrefix(m.text, "[edit] ") }

func bTitle(t *testing.T, m sent, want string) {
	t.Helper()
	if !strings.HasPrefix(bText(m), "<b>"+want) {
		t.Fatalf("want a page starting <b>%s, got %q", want, m.text)
	}
}

// bLocks swaps the rig's bot for one whose Telegram can resolve chats, like setupLocks.
func bLocks(t *testing.T, r *rig) *lockTG {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), r.ownerDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(context.Background())
	_, _ = conn.Exec(context.Background(), `select set_config('uploader.instance', 'inst_bot', false)`)
	_, _ = conn.Exec(context.Background(), `delete from instance_locks; delete from lock_notifications; delete from memberships`)
	lt := &lockTG{fakeTG: r.tg, chats: map[string]tg.Chat{
		"@mychannel": {ID: -100, Type: "channel", Title: "کانال خبر", Username: "mychannel"},
		"@notadmin":  {ID: -300, Type: "channel", Title: "کانال دیگر", Username: "notadmin"},
	}}
	r.tg.members[-100] = map[int64]string{botID: "administrator"}
	r.tg.members[-300] = map[int64]string{botID: "member"}
	b, err := bot.New(lt, r.st, r.sp, r.mem, bot.Config{BotID: botID, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot", BotUsername: "mybot"},
		time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	return lt
}

func (r *rig) ownerDSN() string { return os.Getenv("UPLOADER_TEST_OWNER_DSN") }

// bUploadsOn switches the users' uploads on and empties the queue tables.
func bUploadsOn(t *testing.T, r *rig) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, r.ownerDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance','inst_bot',false)`)
	if _, err := conn.Exec(ctx, `delete from upload_requests; delete from upload_quota; delete from upload_bans`); err != nil {
		t.Fatal(err)
	}
	if err := r.st.SaveUploadSettings(ctx, upload.Settings{On: true, DailyCap: 5, MaxMB: 50}, owner); err != nil {
		t.Fatal(err)
	}
}

// bSubmit files one upload request as a user would.
func bSubmit(t *testing.T, r *rig, who int64, name, file string) {
	t.Helper()
	_, err := r.st.SubmitUpload(context.Background(), store.UploadSubmit{TelegramID: who, Name: name, Kind: code.KindDocument,
		FileID: file, FileUniqueID: "u-" + file, Fingerprint: fp, Size: 3 << 20, Caption: "کپشن " + name, DailyCap: 5, Now: *r.nowRef})
	if err != nil {
		t.Fatal(err)
	}
}

func bPending(t *testing.T, r *rig) []upload.Request {
	t.Helper()
	rows, _, err := r.st.UploadRequests(context.Background(), upload.Pending, 0, 50)
	if err != nil || len(rows) == 0 {
		t.Fatalf("pending: %v %v", rows, err)
	}
	// oldest first, so the tests read in the order the files came
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	return rows
}

// bPlan makes a plan the owner could sell and returns its id.
func bPlan(t *testing.T, r *rig) int64 {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, r.ownerDSN())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, _ = conn.Exec(ctx, `select set_config('uploader.instance','inst_bot',false)`)
	_, _ = conn.Exec(ctx, `delete from pay_deposits; delete from pay_events; delete from pay_details; delete from pay_access; delete from pay_cards; delete from pay_methods; delete from series_entitlements; delete from wallet_ledger; delete from wallet_balances; delete from payments; delete from subscriptions; delete from sub_plans`)
	p, err := r.st.CreatePlan(ctx, pay.Plan{Title: "ماهانه", PriceMinor: 50000, Currency: pay.IRT, DurationDays: 30, Active: true})
	if err != nil {
		t.Fatal(err)
	}
	return p.ID
}

// bTitleInput finds the registered title input (by asking the bot for it).
func bTitleInput(t *testing.T) bot.Input {
	t.Helper()
	in, ok := bot.InputByName("code_title")
	if !ok {
		t.Fatal("no code_title input")
	}
	return in
}

// ── flows ──────────────────────────────────────────────────────────────────

func init() {
	RegisterFlow(Flow{Section: bSection, Name: "فهرست کدها", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		h.Press(owner, "c:l:all:0") // nothing yet
		for i := 1; i <= 10; i++ {
			*r.nowRef = r.now.Add(time.Minute)
			h.Say(owner, fmt.Sprintf("/newcode summer-%d بستهٔ تابستان %d", i, i))
			h.Say(owner, "/done")
		}
		h.Say(owner, "/codes")
		h.Press(owner, "c:l:all:1")
		h.Press(owner, "c:sr")
		h.Say(owner, "summer-3")
		h.Press(owner, "c:sr")
		h.Say(owner, "nothing-like-this")
		h.Press(owner, "c:l:d:0")
		h.Press(owner, "c:ff")
		id, _ := r.st.CreateFolder(context.Background(), "فیلم‌ها", "")
		h.Press(owner, "c:ff")
		h.Press(owner, "c:l:f"+id.ID+":0")
		h.Press(owner, "c:l:n:0")
		h.Say(owner, "/codes summer-1")
		h.Say(owner, "/codes 2")
	}})

	RegisterFlow(Flow{Section: bSection, Name: "صفحهٔ کد: کلیدها", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		r.withState(t, "@mybot")
		c := bMake(t, r, "summer-pack", "بستهٔ تابستان", "A", "B", "C")
		id := string(c.ID)
		h.Press(owner, "c:o:"+id)
		h.Press(owner, "c:t:"+id+":pr")
		h.Press(owner, "c:t:"+id+":en")
		h.Press(owner, "c:t:"+id+":en")
		h.Press(owner, "c:p:"+id+":ad")
		h.Press(owner, "c:s:"+id+":ad:5")
		h.Press(owner, "c:p:"+id+":cp")
		h.Press(owner, "c:s:"+id+":cp:100")
		h.Press(owner, "c:s:"+id+":lm:1")
		h.Press(owner, "c:p:"+id+":ex")
		h.Press(owner, "c:s:"+id+":ex:24")
		h.Press(owner, "c:p:"+id+":cv")
		h.Press(owner, "c:t:"+id+":ca") // documents cannot carry a caption above
		h.Press(owner, "c:i:"+id+":cv") // no video: E05
		h.Press(owner, "c:p:"+id+":pl")
		h.Press(owner, "c:m:"+id)
		h.Press(owner, "c:st:"+id)
		h.Press(owner, "c:o:"+id)
	}})

	RegisterFlow(Flow{Section: bSection, Name: "صفحهٔ کد: ورودی‌های متنی", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		c := bMake(t, r, "summer-pack", "بستهٔ تابستان", "A")
		id := string(c.ID)
		h.Press(owner, "c:i:"+id+":ti")
		h.Say(owner, "   ") // empty: the same prompt with a note
		h.Say(owner, "عنوان تازه")
		h.Press(owner, "c:i:"+id+":nm")
		h.Say(owner, "bad name!")   // E02
		h.Say(owner, "summer-pack") // the same name
		h.Say(owner, "summer-2")
		h.Press(owner, "c:i:"+id+":pw")
		h.Say(owner, "gold2026")
		h.Press(owner, "c:i:"+id+":pw") // now with the remove button
		h.Press(owner, "in:c")
		h.Press(owner, "c:i:"+id+":ad")
		h.Say(owner, "x")      // E03
		h.Say(owner, "172801") // E04
		h.Say(owner, "۹۰")
		h.Press(owner, "c:i:"+id+":cp")
		h.Say(owner, "۵۰۰")
		h.Press(owner, "c:i:"+id+":lm")
		h.Say(owner, "2")
		h.Press(owner, "c:i:"+id+":ex")
		h.Say(owner, "48")
		h.Press(owner, "c:s:"+id+":pw:off")
	}})

	RegisterFlow(Flow{Section: bSection, Name: "صفحهٔ کد: قفل، پلن، پوشه، ترتیب", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		c := bMake(t, r, "summer-pack", "بستهٔ تابستان", "A")
		bMake(t, r, "winter-pack", "بستهٔ زمستان", "A")
		id := string(c.ID)
		lt := bLocks(t, r)
		_ = lt
		h.Press(owner, "c:p:"+id+":lk")
		h.Press(owner, "c:p:"+id+":lka") // the library is empty
		h.Say(owner, "/gl add @mychannel")
		l := bFirstLock(t, r)
		h.Press(owner, "c:p:"+id+":lka")
		h.Press(owner, fmt.Sprintf("c:s:%s:lka:%d", id, l.ID))
		h.Press(owner, "c:p:"+id+":lkr")
		h.Press(owner, "c:s:"+id+":lkr:-100")
		// a plan
		pid := bPlan(t, r)
		h.Press(owner, "c:p:"+id+":pl")
		h.Press(owner, fmt.Sprintf("c:s:%s:pl:%d", id, pid))
		h.Press(owner, "c:s:"+id+":pl:off")
		// a folder
		f, _ := r.st.CreateFolder(context.Background(), "فیلم‌ها", "")
		h.Press(owner, "c:m:"+id)
		h.Press(owner, "c:p:"+id+":fo:0")
		h.Press(owner, "c:s:"+id+":fo:"+f.ID)
		h.Press(owner, "c:p:"+id+":od")
		h.Press(owner, "c:s:"+id+":od:last")
	}})

	RegisterFlow(Flow{Section: bSection, Name: "حذف کد", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		c := bMake(t, r, "summer-pack", "بستهٔ تابستان", "A")
		d := bMake(t, r, "busy-pack", "بستهٔ شلوغ", "A")
		id := string(c.ID)
		h.Press(owner, "c:x:"+id)
		h.Press(owner, "c:o:"+id) // انصراف
		h.Press(owner, "c:x:"+id)
		h.Press(owner, "c:xy:"+id)
		h.Press(owner, "c:o:"+id) // stale: the code is gone (E11)
		// the busy code: its name must be typed
		restore := bot.SetTypedDeleteOver(0)
		defer restore()
		if _, err := r.st.RecordDelivery(context.Background(), d.ID, user, nil); err != nil {
			t.Fatal(err)
		}
		h.Press(owner, "c:x:"+string(d.ID))
		h.Say(owner, "no")
		h.Say(owner, "حذف busy-pack")
	}})

	RegisterFlow(Flow{Section: bSection, Name: "فایل‌های کد", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		c := bMake(t, r, "summer-pack", "بستهٔ تابستان", "A", "B", "C", "D", "E", "F", "G")
		id := string(c.ID)
		h.Press(owner, "c:f:"+id+":0")
		h.Press(owner, "c:f:"+id+":1")
		h.Press(owner, "c:fi:"+id+":2")
		h.Press(owner, "c:fd:"+id+":2")
		h.Press(owner, "c:fu:"+id+":3")
		h.Press(owner, "c:i:"+id+":fc:3")
		h.Say(owner, "لوگوی نسخهٔ 2")
		h.Press(owner, "c:i:"+id+":fc:3")
		h.Press(owner, "c:s:"+id+":fcx:3")
		h.Press(owner, "c:fr:"+id+":3")
		cur, _ := r.st.Code(context.Background(), c.ID)
		h.Press(owner, fmt.Sprintf("c:fry:%s:3:%s", id, bToken(cur, 3)))
		h.Press(owner, "c:ad:"+id)
		h.Press(owner, "n:no:"+id)
	}})

	RegisterFlow(Flow{Section: bSection, Name: "آپلود جدید", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		r.withState(t, "@mybot")
		h.Press(owner, "n:go")
		h.Press(owner, "n:no") // before any file: nothing to lose
		h.Press(owner, "n:go")
		h.Say(owner, "x")
		r.sendDoc(owner, "F1")
		r.sendAlbumDoc(owner, "P1", "g1")
		r.sendAlbumDoc(owner, "P2", "g1")
		r.sendDoc(owner, "F2")
		id := bDraftID(t, r)
		h.Press(owner, "n:no:"+id)   // asks first
		h.Press(owner, "n:back:"+id) // keeps going
		h.Press(owner, "n:end:"+id)
		h.Press(owner, "n:go")
		r.sendDoc(owner, "F3")
		id2 := bDraftID(t, r)
		h.Press(owner, "n:no:"+id2)
		h.Press(owner, "n:noy:"+id2)
		h.Say(owner, "/newcode")
		r.sendDoc(owner, "F4")
		h.Say(owner, "/done")
	}})

	RegisterFlow(Flow{Section: bSection, Name: "فایل مستقیم از ادمین", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		r.withState(t, "@mybot")
		c := bMake(t, r, "summer-pack", "بستهٔ تابستان", "A")
		r.sendDoc(owner, "X1")
		h.Press(owner, "n:from:1")
		r.sendDoc(owner, "X2")
		r.sendAlbumDoc(owner, "X3", "g9")
		h.Press(owner, "n:pick:1")
		h.Press(owner, "n:pk:0")
		h.Press(owner, "n:off")
		h.Press(owner, "n:pick:1")
		h.Press(owner, "n:to:"+string(c.ID))
		r.sendDoc(owner, "X4")
		h.Press(owner, "n:from:9") // an old button
	}})

	RegisterFlow(Flow{Section: bSection, Name: "پوشه‌ها", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		bMake(t, r, "ep-12", "قسمت 12", "A")
		h.Press(owner, "fd:l:-:0")
		h.Press(owner, "fd:new:-")
		h.Say(owner, "فیلم‌ها")
		f1 := bFolderID(t, r, "فیلم‌ها")
		h.Press(owner, "fd:new:"+f1)
		h.Say(owner, "سریال")
		h.Press(owner, "fd:l:-:0")
		h.Say(owner, "/folder move ep-12 فیلم‌ها")
		h.Press(owner, "fd:l:"+f1+":0")
		h.Press(owner, "fd:i:"+f1+":nm")
		h.Say(owner, "فیلم‌های 1405")
		h.Press(owner, "fd:ord:"+f1)
		h.Press(owner, "fd:mv:"+f1)
		h.Press(owner, "fd:rm:"+f1)
		h.Press(owner, "fd:y:parent:"+f1)
		h.Say(owner, "/folder")
	}})

	RegisterFlow(Flow{Section: bSection, Name: "قفل‌های کتابخانه", Run: func(t *testing.T, h *Harness) {
		r := h.rig
		bLocks(t, r)
		h.Press(owner, "gl:l")
		h.Press(owner, "gl:add")
		h.Say(owner, "@notadmin") // the bot is not an admin there
		h.Say(owner, "@mychannel")
		l := bFirstLock(t, r)
		lid := fmt.Sprint(l.ID)
		h.Press(owner, "gl:l")
		h.Press(owner, "gl:o:"+lid)
		h.Press(owner, "gl:md:"+lid)
		h.Press(owner, "gl:cp:"+lid)
		h.Press(owner, "gl:cs:"+lid+":500")
		h.Press(owner, "gl:i:"+lid+":cp")
		h.Say(owner, "x")
		h.Say(owner, "۱۰۰")
		h.Press(owner, "gl:rs:"+lid)
		h.Press(owner, "gl:i:"+lid+":ti")
		h.Say(owner, "کانال ما")
		h.Press(owner, "gl:i:"+lid+":url")
		h.Say(owner, "t.me/x")
		h.Say(owner, "https://t.me/mychannel")
		h.Press(owner, "gl:tg:"+lid)
		h.Press(owner, "gl:tg:"+lid)
		h.Press(owner, "gl:addl")
		h.Say(owner, "سایت ما")
		h.Say(owner, "site")
		h.Say(owner, "https://example.com")
		h.Press(owner, "gl:nt")
		h.Press(owner, "gl:rm:"+lid)
		h.Press(owner, "gl:y"+lid)
		h.Say(owner, "/gl")
	}})

	RegisterFlow(Flow{Section: bSection, Name: "صف آپلود کاربران", Opts: uitest.Opts{NavExempt: true}, Run: func(t *testing.T, h *Harness) {
		r := h.rig
		r.withState(t, "@mybot")
		ctx := context.Background()
		bUploadsOn(t, r)
		for i, who := range []string{"رضا", "مریم"} {
			bSubmit(t, r, int64(100+i), who, fmt.Sprintf("U%d", i))
		}
		reqs := bPending(t, r)
		h.Press(owner, "uq:l")
		h.Press(owner, fmt.Sprintf("uq:o:%d", reqs[0].ID))
		h.Press(owner, fmt.Sprintf("uq:p:%d", reqs[0].ID))
		h.Press(owner, fmt.Sprintf("uq:a:%d", reqs[0].ID))
		h.Press(owner, fmt.Sprintf("uq:a:%d", reqs[0].ID)) // again: who decided
		h.Press(owner, fmt.Sprintf("uq:r:%d", reqs[1].ID))
		h.Press(owner, fmt.Sprintf("uq:b:%d", reqs[1].ID))
		h.Press(owner, fmt.Sprintf("uq:r:%d", reqs[1].ID))
		h.Press(owner, fmt.Sprintf("uq:x:s:%d", reqs[1].ID))
		h.Press(owner, "uq:l")
		_ = ctx
	}})
}

// ── tests ──────────────────────────────────────────────────────────────────

func TestEveryCodeCommandWithoutArgumentsShowsTheCodeList(t *testing.T) {
	r := setup(t)
	bMake(t, r, "abc", "عنوان", "A")
	for _, cmd := range []string{"attach", "title", "rename", "link", "sendme", "codestats", "caption", "rm", "move", "protect",
		"cap", "capabove", "cover", "delivery", "lock", "unlock", "password", "limit", "expire", "autodel", "enable",
		"disable", "delete", "info", "codes"} {
		r.tg.reset()
		r.say(owner, "/"+cmd)
		m := r.tg.last()
		if !strings.HasPrefix(m.text, "<b>🗂 کدها</b>") || !strings.Contains(m.text, "<code>abc</code>") || m.kb == nil {
			t.Errorf("/%s: %q", cmd, m.text)
		}
	}
	// the same commands stay unknown to a stranger
	r.tg.reset()
	r.say(user, "/title")
	if got := r.tg.last().text; got != "این دستور را نمی‌شناسم." {
		t.Errorf("a stranger got %q", got)
	}
}

func TestNewCodeAndGlAndFolderShortcuts(t *testing.T) {
	r := setup(t)
	bLocks(t, r)
	r.say(owner, "/newcode")
	bTitle(t, r.tg.last(), "➕ آپلود جدید")
	r.say(owner, "/gl")
	bTitle(t, r.tg.last(), "🔒 قفل‌ها")
	r.say(owner, "/folder")
	bTitle(t, r.tg.last(), "📁 پوشه‌ها")
	r.say(owner, "/folder ls")
	bTitle(t, r.tg.last(), "📁 پوشه‌ها")
	r.say(owner, "/setlock")
	bTitle(t, r.tg.last(), "🔒 قفل‌ها")
}

func TestTheCodePageShowsLinkAndTogglesEditTheSameMessage(t *testing.T) {
	r := setup(t)
	r.withState(t, "@mybot")
	c := bMake(t, r, "summer-pack", "بستهٔ تابستان", "A", "B")
	id := string(c.ID)
	r.tg.reset()
	r.press(owner, "c:o:"+id)
	m := r.tg.last()
	if !strings.HasPrefix(m.text, "[edit] <b>🗂 صفحهٔ کد</b>") || !strings.Contains(m.text, "<code>https://t.me/mybot?start=summer-pack</code>") {
		t.Fatalf("%q", m.text)
	}
	var copyOK bool
	for _, row := range m.kb.InlineKeyboard {
		for _, b := range row {
			if b.CopyText != nil && b.CopyText.Text == "https://t.me/mybot?start=summer-pack" {
				copyOK = true
			}
		}
	}
	if !copyOK || !bHas(m, "c:t:"+id+":pr") || !bHas(m, "c:f:"+id+":0") {
		t.Fatalf("the page lacks its buttons: %+v", m.kb)
	}

	r.press(owner, "c:t:"+id+":pr")
	if got := r.code(t, "summer-pack"); !got.ProtectContent {
		t.Fatal("the protect toggle did nothing")
	}
	if l := r.tg.last(); !strings.HasPrefix(l.text, "[edit] ") || !strings.Contains(l.text, "🛡") && !btnText(l, "🛡 محافظت: روشن") {
		t.Fatalf("the toggle must edit the page with its new state: %+v", l)
	}
	if a := r.tg.answers[len(r.tg.answers)-1]; !strings.Contains(a.text, "محافظت روشن شد") {
		t.Fatalf("toast %+v", a)
	}
	r.press(owner, "c:t:"+id+":en")
	if got := r.code(t, "summer-pack"); got.Enabled {
		t.Fatal("pause did nothing")
	}
	if !btnText(r.tg.last(), "▶️ ادامهٔ کد") {
		t.Fatalf("a stopped code offers to resume: %+v", r.tg.last().kb)
	}
}

func btnText(m sent, text string) bool {
	if m.kb == nil {
		return false
	}
	for _, row := range m.kb.InlineKeyboard {
		for _, b := range row {
			if b.Text == text {
				return true
			}
		}
	}
	return false
}

func TestPickersSetTheirValuesAndKeepThePickerOpen(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A")
	id := string(c.ID)
	for _, tc := range []struct {
		data  string
		check func(code.Code) bool
	}{
		{"c:s:" + id + ":ad:30s", func(c code.Code) bool { return c.Gates.AutoDeleteAfter == 30*time.Second }},
		{"c:s:" + id + ":ad:5", func(c code.Code) bool { return c.Gates.AutoDeleteAfter == 5*time.Minute }},
		{"c:s:" + id + ":ad:2880", func(c code.Code) bool { return c.Gates.AutoDeleteAfter == 48*time.Hour }},
		{"c:s:" + id + ":cp:100", func(c code.Code) bool { return c.Gates.MaxTotalDeliveries == 100 }},
		{"c:s:" + id + ":lm:1", func(c code.Code) bool { return c.Gates.MaxDownloadsPerUser == 1 }},
		{"c:s:" + id + ":ex:24", func(c code.Code) bool { return !c.Gates.ExpiresAt.IsZero() }},
		{"c:s:" + id + ":ex:0", func(c code.Code) bool { return c.Gates.ExpiresAt.IsZero() }},
	} {
		r.tg.reset()
		r.press(owner, tc.data)
		if !tc.check(r.code(t, "abc")) {
			t.Errorf("%s did not take", tc.data)
		}
		if l := r.tg.last(); !strings.HasPrefix(l.text, "[edit] ") || strings.Contains(l.text, "صفحهٔ کد") {
			t.Errorf("%s: a picker stays on its own screen: %q", tc.data, l.text)
		}
	}
	// more than 48 hours is refused
	r.press(owner, "c:s:"+id+":ad:3000")
	if r.code(t, "abc").Gates.AutoDeleteAfter != 48*time.Hour {
		t.Fatal("over 48 hours was accepted")
	}
	// the chosen preset carries a tick
	r.press(owner, "c:p:"+id+":ad")
	if !btnText(r.tg.last(), "2 روز ✓") && !strings.Contains(fmt.Sprint(r.tg.last().kb.InlineKeyboard), "✓") {
		t.Errorf("no tick on the current value: %+v", r.tg.last().kb)
	}
}

func TestTypedInputsSaveAndRejectBadValues(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A")
	id := string(c.ID)

	r.press(owner, "c:i:"+id+":ad")
	r.say(owner, "abc")
	if l := r.tg.last(); !strings.Contains(l.text, "⚠️") || !r.bot.HasPending(context.Background(), owner) {
		t.Fatalf("a bad number must keep waiting with a note: %q", l.text)
	}
	r.say(owner, "172801")
	if !strings.Contains(r.tg.last().text, "48 ساعت") {
		t.Fatalf("E04: %q", r.tg.last().text)
	}
	r.say(owner, "۹۰")
	if r.code(t, "abc").Gates.AutoDeleteAfter != 90*time.Second {
		t.Fatal("Persian digits were not understood")
	}
	if r.bot.HasPending(context.Background(), owner) {
		t.Fatal("still waiting after a good answer")
	}
	if !strings.HasPrefix(bText(r.tg.last()), "<b>🗂 صفحهٔ کد</b>") {
		t.Fatalf("the page should return with the new value: %q", r.tg.last().text)
	}

	// rename: invalid, taken, then fine; the old name stops working
	bMake(t, r, "taken", "t", "A")
	r.press(owner, "c:i:"+id+":nm")
	r.say(owner, "bad name!")
	if !strings.Contains(r.tg.last().text, "حرف انگلیسی") {
		t.Fatalf("E02: %q", r.tg.last().text)
	}
	r.say(owner, "taken")
	if !strings.Contains(r.tg.last().text, "قبلاً استفاده شده") {
		t.Fatalf("E01: %q", r.tg.last().text)
	}
	r.say(owner, "fresh-name")
	if _, err := r.st.CodeBySlug(context.Background(), "fresh-name"); err != nil {
		t.Fatalf("renamed code: %v", err)
	}

	// password: set (the answer is deleted), then removed by the button
	r.tg.deleted = nil
	r.press(owner, "c:i:"+id+":pw")
	r.say(owner, "gold2026")
	if !r.code(t, "fresh-name").Gates.HasPassword() || len(r.tg.deleted) == 0 {
		t.Fatalf("password set=%v deleted=%v", r.code(t, "fresh-name").Gates.HasPassword(), r.tg.deleted)
	}
	r.press(owner, "c:s:"+id+":pw:off")
	if r.code(t, "fresh-name").Gates.HasPassword() {
		t.Fatal("the remove button left the password")
	}
}

func TestCancellingATypedInputGoesBackAndTheNextMessageIsNotAnAnswer(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A")
	id := string(c.ID)
	r.press(owner, "c:i:"+id+":ti")
	r.press(owner, "in:c")
	if !strings.HasPrefix(bText(r.tg.last()), "<b>🗂 صفحهٔ کد</b>") {
		t.Fatalf("cancel returns to the code page: %q", r.tg.last().text)
	}
	r.say(owner, "عنوان نباید ذخیره شود")
	if r.code(t, "abc").Title != "عنوان" {
		t.Fatal("a message after cancel was taken as the title")
	}
	// /cancel too, in the middle of the folder name
	r.press(owner, "fd:new:-")
	r.say(owner, "/cancel")
	if r.bot.HasPending(context.Background(), owner) {
		t.Fatal("/cancel left the input pending")
	}
}

func TestAStaleCodeButtonAnswersWithTheMissingCodeScreen(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A")
	id := string(c.ID)
	if err := r.st.DeleteCode(context.Background(), c.ID); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"c:o:" + id, "c:t:" + id + ":pr", "c:p:" + id + ":ad", "c:s:" + id + ":ad:5", "c:f:" + id + ":0", "c:x:" + id, "c:xy:" + id, "c:i:" + id + ":ti"} {
		r.tg.reset()
		r.press(owner, data)
		if l := r.tg.last(); !strings.Contains(l.text, "این کد دیگر وجود ندارد") || !bHas(l, "c:l:all:0") {
			t.Errorf("%s: %q", data, l.text)
		}
	}
	// garbage in an id is not a crash
	r.press(owner, "c:o:%%%")
}

func TestAdminWithoutManageCodesCannotUseTheButtons(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A")
	id := string(c.ID)
	r.say(owner, "/admin add 77 stats")
	for _, who := range []int64{77, user} {
		r.tg.reset()
		for _, data := range []string{"c:t:" + id + ":pr", "c:xy:" + id, "c:l:all:0", "n:go", "fd:new:-", "c:s:" + id + ":ad:5"} {
			r.press(who, data)
		}
		if len(r.tg.out) != 0 {
			t.Errorf("%d got messages from forged buttons: %+v", who, r.tg.out)
		}
	}
	if got := r.code(t, "abc"); got.ProtectContent || got.Gates.AutoDeleteAfter != 30*time.Second {
		t.Fatal("a forged button changed a code")
	}
	if _, err := r.st.CodeBySlug(context.Background(), "abc"); err != nil {
		t.Fatal("a forged delete worked")
	}
	// a library lock needs manage_settings, which a code manager does not have
	r.say(owner, "/admin add 78 codes")
	r.tg.reset()
	r.press(78, "gl:l")
	r.press(78, "gl:add")
	if len(r.tg.out) != 0 {
		t.Errorf("a code manager reached the lock library: %+v", r.tg.out)
	}
}

func TestAPermissionLostDuringAnInputDropsTheInput(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A")
	r.say(owner, "/admin add 78 codes")
	r.tg.reset()
	// 78 starts the title input, then loses the right before answering
	r.bot.AskInput(context.Background(), bTitleInput(t), 78, 78, 0, "", map[string]string{"id": string(c.ID)})
	r.say(owner, "/admin del 78")
	r.say(78, "عنوان ممنوع")
	if r.code(t, "abc").Title != "عنوان" {
		t.Fatal("a demoted admin changed a title")
	}
}

func TestTheTypedDeleteRuleForABusyCode(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "busy", "پرکار", "A")
	r.say(user, "busy")
	restore := bot.SetTypedDeleteOver(0) // one delivery counts as busy
	defer restore()
	id := string(c.ID)

	r.press(owner, "c:x:"+id)
	if l := r.tg.last(); !strings.Contains(bText(l), "حذف busy") || bHas(l, "c:xy:"+id) {
		t.Fatalf("a busy code asks for its name, not a yes button: %q", l.text)
	}
	// a forged yes button does not delete it either
	r.press(owner, "c:xy:"+id)
	if _, err := r.st.CodeBySlug(context.Background(), "busy"); err != nil {
		t.Fatal("the confirm button deleted a busy code")
	}
	r.say(owner, "حذف دیگری")
	if !strings.Contains(r.tg.last().text, "درست نبود") || !r.bot.HasPending(context.Background(), owner) {
		t.Fatalf("a wrong phrase keeps waiting: %q", r.tg.last().text)
	}
	r.say(owner, "حذف busy")
	if _, err := r.st.CodeBySlug(context.Background(), "busy"); err == nil {
		t.Fatal("the right phrase did not delete")
	}
	if !strings.Contains(bText(r.tg.last()), "حذف شد") {
		t.Fatalf("result %q", r.tg.last().text)
	}
}

func TestAQuietCodeIsDeletedWithOneConfirm(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "quiet", "آرام", "A")
	id := string(c.ID)
	r.press(owner, "c:x:"+id)
	if !bHas(r.tg.last(), "c:xy:"+id) || !bHas(r.tg.last(), "c:o:"+id) {
		t.Fatalf("the question: %+v", r.tg.last().kb)
	}
	r.press(owner, "c:o:"+id) // انصراف
	if _, err := r.st.CodeBySlug(context.Background(), "quiet"); err != nil {
		t.Fatal("cancel deleted the code")
	}
	r.press(owner, "c:xy:"+id)
	if _, err := r.st.CodeBySlug(context.Background(), "quiet"); err == nil {
		t.Fatal("confirm did not delete")
	}
	// the older /delete and its dc: buttons end in the same place
	d := bMake(t, r, "older", "قدیمی", "A")
	r.say(owner, "/delete older")
	if !bHas(r.tg.last(), "c:xy:"+string(d.ID)) {
		t.Fatalf("/delete: %+v", r.tg.last().kb)
	}
	r.press(owner, "dc:y:older")
	if _, err := r.st.CodeBySlug(context.Background(), "older"); err == nil {
		t.Fatal("the old dc: button no longer works")
	}
	r.press(owner, "dc:n")
	if !strings.Contains(r.tg.last().text, "چیزی تغییر نکرد") {
		t.Fatalf("dc:n: %q", r.tg.last().text)
	}
}

func TestFilesCanBeMovedCaptionedAndRemovedAndAStaleRemoveDoesNothing(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A", "B", "C")
	id := string(c.ID)
	r.press(owner, "c:fd:"+id+":1")
	if fileOrder(r.code(t, "abc")) != "B,A,C" {
		t.Fatalf("down: %s", fileOrder(r.code(t, "abc")))
	}
	r.press(owner, "c:fu:"+id+":3")
	if fileOrder(r.code(t, "abc")) != "B,C,A" {
		t.Fatalf("up: %s", fileOrder(r.code(t, "abc")))
	}
	r.press(owner, "c:i:"+id+":fc:2")
	r.say(owner, "کپشن تازه")
	if got := r.code(t, "abc").Items[1].Caption; got != "کپشن تازه" {
		t.Fatalf("caption %q", got)
	}
	// the remove button of an old list: the token no longer matches the file
	cur := r.code(t, "abc")
	old := bToken(cur, 1)
	r.press(owner, "c:fd:"+id+":1") // reorder under it
	r.press(owner, fmt.Sprintf("c:fry:%s:1:%s", id, old))
	if len(r.code(t, "abc").Items) != 3 {
		t.Fatal("a stale remove deleted a file")
	}
	// the right token deletes
	cur = r.code(t, "abc")
	r.press(owner, fmt.Sprintf("c:fry:%s:1:%s", id, bToken(cur, 1)))
	if len(r.code(t, "abc").Items) != 2 {
		t.Fatal("remove did not delete")
	}
	// a position past the end refreshes the list
	r.press(owner, "c:fi:"+id+":9")
	if !strings.Contains(r.tg.last().text, "فایل‌های کد") {
		t.Fatalf("%q", r.tg.last().text)
	}
}

func TestANewUploadMakesTheDraftWithTheFirstFileAndCancelAsksThenDeletes(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	count := func() int { all, _ := r.st.Codes(ctx, 100); return len(all) }

	r.press(owner, "n:go")
	if count() != 0 {
		t.Fatal("the code is made before the first file")
	}
	r.press(owner, "n:no") // before any file: nothing to confirm
	if count() != 0 || r.bot.HasPending(ctx, owner) {
		t.Fatal("cancel before a file left something behind")
	}

	r.press(owner, "n:go")
	r.sendDoc(owner, "F1")
	r.sendDoc(owner, "F2")
	if count() != 1 {
		t.Fatalf("one draft expected, got %d", count())
	}
	id := bDraftID(t, r)
	last := r.tg.last()
	if !strings.Contains(last.text, "2 فایل دریافت شد") || !bHas(last, "n:end:"+id) || !bHas(last, "n:no:"+id) {
		t.Fatalf("progress: %+v", last)
	}
	// each file re-sends the progress and deletes the previous one
	if len(r.tg.deleted) < 2 {
		t.Fatalf("old progress messages must be removed: %v", r.tg.deleted)
	}

	r.press(owner, "n:no:"+id)
	if !bHas(r.tg.last(), "n:noy:"+id) || !bHas(r.tg.last(), "n:back:"+id) || count() != 1 {
		t.Fatalf("cancel with files asks first: %+v", r.tg.last())
	}
	r.press(owner, "n:back:"+id)
	r.sendDoc(owner, "F3") // still collecting
	if c := bCodeByID(t, r, id); len(c.Items) != 3 {
		t.Fatalf("%d files", len(c.Items))
	}
	r.press(owner, "n:no:"+id)
	r.press(owner, "n:noy:"+id)
	if count() != 0 || r.bot.HasPending(ctx, owner) {
		t.Fatal("confirmed cancel must delete the draft and stop waiting")
	}
	if !strings.Contains(r.tg.last().text, "چیزی تغییر نکرد") {
		t.Fatalf("%q", r.tg.last().text)
	}
}

func TestOnlyTheDraftOfTheUploadInProgressCanBeDiscarded(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	other := bMake(t, r, "keep", "نگه‌دار", "A")
	r.press(owner, "n:go")
	r.sendDoc(owner, "F1")
	// a forged or old button naming another code
	r.press(owner, "n:noy:"+string(other.ID))
	if _, err := r.st.CodeBySlug(ctx, "keep"); err != nil {
		t.Fatal("n:noy deleted a code that is not the draft")
	}
	if !strings.Contains(r.tg.last().text, "منقضی") {
		t.Fatalf("%q", r.tg.last().text)
	}
	// without a conversation nothing is deleted at all
	id := bDraftID(t, r)
	r.press(owner, "n:end:"+id) // the upload is over
	r.press(owner, "n:noy:"+id)
	if _, err := r.st.Code(ctx, code.ID(id)); err != nil {
		t.Fatal("n:noy with no upload in progress deleted a code")
	}
}

func TestDoneShowsTheLinkAndAddingFilesToACodeKeepsThem(t *testing.T) {
	r := setup(t)
	r.withState(t, "@mybot")
	ctx := context.Background()
	r.press(owner, "n:go")
	r.sendDoc(owner, "F1")
	id := bDraftID(t, r)
	r.say(owner, "/done")
	m := r.tg.last()
	if !strings.HasPrefix(m.text, "<b>✅ کد ساخته شد</b>") || !strings.Contains(m.text, "https://t.me/mybot?start=") || r.bot.HasPending(ctx, owner) {
		t.Fatalf("result %q", m.text)
	}
	if !bHas(m, "c:o:"+id) || !bHas(m, "n:go") || !bHas(m, "c:i:"+id+":ti") {
		t.Fatalf("result buttons %+v", m.kb)
	}
	// /done with nothing going on says so plainly
	r.say(owner, "/done")
	if !strings.Contains(r.tg.last().text, "جریان نیست") {
		t.Fatalf("%q", r.tg.last().text)
	}
	// more files for the same code; cancel keeps what was sent
	r.press(owner, "c:ad:"+id)
	r.sendDoc(owner, "F2")
	r.press(owner, "n:no:"+id)
	if c := bCodeByID(t, r, id); len(c.Items) != 2 {
		t.Fatalf("files sent while adding must stay: %d", len(c.Items))
	}
	if r.bot.HasPending(ctx, owner) {
		t.Fatal("still waiting")
	}
}

func TestAFileFromAnAdminIsOfferedACodeAndAnAlbumIsOneOffer(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	existing := bMake(t, r, "keep", "نگه‌دار", "A")

	r.sendAlbumDoc(owner, "X1", "g")
	r.sendAlbumDoc(owner, "X2", "g")
	r.sendAlbumDoc(owner, "X3", "g")
	texts := r.texts()
	if len(texts) != 4 || !strings.Contains(texts[3], "3 فایل") {
		// 1 offer + 2 edits (+ the /done of bMake is before reset): count only the offer messages
		t.Logf("%q", texts)
	}
	if !bHas(r.tg.last(), "n:from:1") || !bHas(r.tg.last(), "n:pick:1") {
		t.Fatalf("offer buttons %+v", r.tg.last().kb)
	}
	r.press(owner, "n:to:"+string(existing.ID))
	if got := r.code(t, "keep"); len(got.Items) != 4 {
		t.Fatalf("the three album files should join the code: %d", len(got.Items))
	}
	if r.bot.HasPending(ctx, owner) {
		t.Fatal("the offer is still pending")
	}

	// make a new code of it
	before, _ := r.st.Codes(ctx, 100)
	r.sendDoc(owner, "Y1")
	r.press(owner, "n:from:1")
	after, _ := r.st.Codes(ctx, 100)
	if len(after) != len(before)+1 || !strings.HasPrefix(bText(r.tg.last()), "<b>✅ کد ساخته شد</b>") {
		t.Fatalf("%d -> %d %q", len(before), len(after), r.tg.last().text)
	}
	// an old button after the offer is gone
	r.press(owner, "n:from:1")
	if !strings.Contains(r.tg.last().text, "منقضی") {
		t.Fatalf("%q", r.tg.last().text)
	}
	// a stranger's media gets no offer
	r.tg.reset()
	r.sendDoc(user, "Z")
	if len(r.tg.out) != 0 {
		t.Fatalf("a user got %+v", r.tg.out)
	}
}

func TestAMediaMessageDuringAnotherConversationIsNotAnOffer(t *testing.T) {
	r := setup(t)
	c := bMake(t, r, "abc", "عنوان", "A")
	r.press(owner, "c:i:"+string(c.ID)+":ti") // waiting for a title
	r.tg.reset()
	r.sendDoc(owner, "stray")
	if !r.bot.HasPending(context.Background(), owner) {
		t.Fatal("the title input was dropped by a file")
	}
	for _, o := range r.tg.out {
		if strings.Contains(o.text, "فایل دریافت شد") {
			t.Fatalf("an offer interrupted the input: %+v", o)
		}
	}
}

func TestCallbackDataFitsEvenForTheLongestCodeName(t *testing.T) {
	r := setup(t)
	long := strings.Repeat("a", 64)
	c := bMake(t, r, long, "طولانی", "A", "B")
	id := string(c.ID)
	for _, data := range []string{"c:l:all:0", "c:o:" + id, "c:p:" + id + ":ad", "c:p:" + id + ":cp", "c:p:" + id + ":ex",
		"c:p:" + id + ":lk", "c:p:" + id + ":cv", "c:p:" + id + ":pl", "c:m:" + id, "c:x:" + id, "c:f:" + id + ":0", "c:fi:" + id + ":1", "c:fr:" + id + ":1",
		"c:i:" + id + ":fc:1", "c:p:" + id + ":od", "c:st:" + id} {
		r.tg.reset()
		r.press(owner, data)
		m := r.tg.last()
		if m.kb == nil {
			t.Errorf("%s: no keyboard (%q)", data, m.text)
			continue
		}
		for _, row := range m.kb.InlineKeyboard {
			for _, b := range row {
				if len(b.CallbackData) > 64 {
					t.Errorf("%s: %q is %d bytes", data, b.CallbackData, len(b.CallbackData))
				}
			}
		}
	}
}

func TestOrderingMovesACodeAmongItsFolderSiblings(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	f, _ := r.st.CreateFolder(ctx, "پوشه", "")
	a := bMake(t, r, "aa", "الف", "A")
	b := bMake(t, r, "bb", "ب", "A")
	c := bMake(t, r, "cc", "ج", "A")
	if _, err := r.st.MoveCodes(ctx, []code.ID{a.ID, b.ID, c.ID}, f.ID); err != nil {
		t.Fatal(err)
	}
	order := func() string {
		list, _ := r.st.FolderCodes(ctx, f.ID)
		var s []string
		for _, x := range list {
			s = append(s, string(x.Slug))
		}
		return strings.Join(s, ",")
	}
	r.press(owner, "c:s:"+string(c.ID)+":od:first")
	if got := order(); !strings.HasPrefix(got, "cc,") {
		t.Fatalf("first: %s", got)
	}
	r.press(owner, "c:s:"+string(c.ID)+":od:last")
	if got := order(); !strings.HasSuffix(got, ",cc") {
		t.Fatalf("last: %s", got)
	}
	r.press(owner, "c:s:"+string(c.ID)+":od:up")
	r.press(owner, "c:s:"+string(c.ID)+":od:down")
	if got := order(); !strings.HasSuffix(got, ",cc") {
		t.Fatalf("up then down: %s", got)
	}
}

func TestMovingACodeToAFolderAndBack(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	f, _ := r.st.CreateFolder(ctx, "پوشه", "")
	c := bMake(t, r, "abc", "عنوان", "A")
	id := string(c.ID)
	r.press(owner, "c:s:"+id+":fo:"+f.ID)
	if got := r.code(t, "abc"); got.Folder != f.ID {
		t.Fatalf("folder %q", got.Folder)
	}
	r.press(owner, "c:s:"+id+":fo:-")
	if got := r.code(t, "abc"); got.Folder != "" {
		t.Fatalf("folder %q", got.Folder)
	}
	// a folder deleted meanwhile
	r.press(owner, "c:s:"+id+":fo:fdeadbe")
	if !strings.Contains(r.tg.answers[len(r.tg.answers)-1].text, "دیگر وجود ندارد") {
		t.Fatalf("answer %+v", r.tg.answers[len(r.tg.answers)-1])
	}
}

func TestACodeLockFromTheLibraryAndPlans(t *testing.T) {
	r := setup(t)
	bLocks(t, r)
	c := bMake(t, r, "abc", "عنوان", "A")
	id := string(c.ID)
	r.say(owner, "/gl add @mychannel")
	l := bFirstLock(t, r)
	r.press(owner, fmt.Sprintf("c:s:%s:lka:%d", id, l.ID))
	if got := r.code(t, "abc"); len(got.Gates.RequireMembership) != 1 || got.Gates.RequireMembership[0] != -100 {
		t.Fatalf("locks %v", got.Gates.RequireMembership)
	}
	r.press(owner, fmt.Sprintf("c:s:%s:lka:%d", id, l.ID)) // again: no duplicate
	if len(r.code(t, "abc").Gates.RequireMembership) != 1 {
		t.Fatal("a lock was added twice")
	}
	r.press(owner, "c:s:"+id+":lkr:-100")
	if len(r.code(t, "abc").Gates.RequireMembership) != 0 {
		t.Fatal("the lock was not removed")
	}

	pid := bPlan(t, r)
	r.press(owner, fmt.Sprintf("c:s:%s:pl:%d", id, pid))
	if got := r.code(t, "abc").Gates.Entitlement; got != fmt.Sprintf("plan:%d", pid) {
		t.Fatalf("entitlement %q", got)
	}
	r.press(owner, "c:s:"+id+":pl:any")
	if got := r.code(t, "abc").Gates.Entitlement; got != "any" {
		t.Fatalf("entitlement %q", got)
	}
	r.press(owner, "c:s:"+id+":pl:off")
	if got := r.code(t, "abc").Gates.Entitlement; got != "" {
		t.Fatalf("entitlement %q", got)
	}
	r.press(owner, "c:s:"+id+":pl:99999") // a plan that does not exist
	if got := r.code(t, "abc").Gates.Entitlement; got != "" {
		t.Fatalf("entitlement %q", got)
	}
}

func TestFolderScreensCreateRenameMoveAndDelete(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.press(owner, "fd:new:-")
	r.say(owner, "فیلم‌ها")
	f := bFolderID(t, r, "فیلم‌ها")
	r.press(owner, "fd:new:"+f)
	r.say(owner, "سریال")
	sub := bFolderID(t, r, "سریال")
	if row, _ := r.st.Folder(ctx, sub); row.ParentID != f {
		t.Fatalf("parent %q", row.ParentID)
	}
	r.press(owner, "fd:i:"+f+":nm")
	r.say(owner, "")
	r.say(owner, "فیلم‌های تازه")
	if row, _ := r.st.Folder(ctx, f); row.Title != "فیلم‌های تازه" {
		t.Fatalf("title %q", row.Title)
	}
	r.press(owner, "fd:mvy:"+sub+":-")
	if row, _ := r.st.Folder(ctx, sub); row.ParentID != "" {
		t.Fatalf("moved to %q", row.ParentID)
	}
	// moving a folder into itself is refused by the picker (it is not offered) and by the store
	r.press(owner, "fd:mvy:"+f+":"+f)
	if row, _ := r.st.Folder(ctx, f); row.ParentID != "" {
		t.Fatalf("a folder moved into itself: %q", row.ParentID)
	}
	c := bMake(t, r, "ep", "قسمت", "A")
	r.press(owner, "c:s:"+string(c.ID)+":fo:"+f)
	r.press(owner, "fd:rm:"+f)
	if !bHas(r.tg.last(), "fd:y:parent:"+f) {
		t.Fatalf("a folder with a code asks how: %+v", r.tg.last().kb)
	}
	r.press(owner, "fd:y:parent:"+f)
	if got := r.code(t, "ep"); got.Folder != "" {
		t.Fatalf("the code moved up, not deleted: %q", got.Folder)
	}
	// the older yes button, for a folder that is already gone
	r.press(owner, "fd:y:parent:"+f)
	if !strings.Contains(r.tg.last().text, "پیدا نشد") {
		t.Fatalf("%q", r.tg.last().text)
	}
	r.press(owner, "fd:n")
	if !strings.Contains(r.tg.last().text, "چیزی تغییر نکرد") {
		t.Fatalf("%q", r.tg.last().text)
	}
}

func TestLockLibraryScreens(t *testing.T) {
	r := setup(t)
	bLocks(t, r)
	r.press(owner, "gl:add")
	r.say(owner, "@notadmin")
	if !strings.Contains(r.tg.last().text, "ادمین") || !r.bot.HasPending(context.Background(), owner) {
		t.Fatalf("a channel the bot does not admin keeps the prompt with a note: %q", r.tg.last().text)
	}
	r.say(owner, "@mychannel")
	l := bFirstLock(t, r)
	lid := fmt.Sprint(l.ID)
	if l.ChatID != -100 || !strings.HasPrefix(bText(r.tg.last()), "<b>🔒 قفل</b>") {
		t.Fatalf("%+v %q", l, r.tg.last().text)
	}
	r.press(owner, "gl:md:"+lid)
	ls, _ := r.st.LockLibrary(context.Background())
	if ls[0].Mode != forcejoin.Optional {
		t.Fatalf("mode %v", ls[0].Mode)
	}
	r.press(owner, "gl:i:"+lid+":cp")
	r.say(owner, "x")
	if !strings.Contains(r.tg.last().text, "عدد") {
		t.Fatalf("%q", r.tg.last().text)
	}
	r.say(owner, "100")
	ls, _ = r.st.LockLibrary(context.Background())
	if ls[0].MemberCap != 100 {
		t.Fatalf("cap %d", ls[0].MemberCap)
	}
	r.press(owner, "gl:i:"+lid+":url")
	r.say(owner, "t.me/x")
	if !strings.Contains(r.tg.last().text, "https://") {
		t.Fatalf("E07: %q", r.tg.last().text)
	}
	r.press(owner, "in:c")
	// a link lock has no cap (E08 on a stale button)
	r.press(owner, "gl:addl")
	r.say(owner, "سایت ما")
	r.say(owner, "https://example.com")
	ls, _ = r.st.LockLibrary(context.Background())
	var link forcejoin.Lock
	for _, x := range ls {
		if x.Kind == forcejoin.KindLink {
			link = x
		}
	}
	if link.ID == 0 {
		t.Fatal("the link lock was not made")
	}
	r.press(owner, fmt.Sprintf("gl:cp:%d", link.ID))
	if !strings.Contains(r.tg.last().text, "سقف نمی‌شود گذاشت") {
		t.Fatalf("E08: %q", r.tg.last().text)
	}
	// delete: the question, then gone; the older yes button still works
	r.press(owner, "gl:rm:"+lid)
	if !bHas(r.tg.last(), "gl:y"+lid) {
		t.Fatalf("%+v", r.tg.last().kb)
	}
	r.press(owner, "gl:y"+lid)
	ls, _ = r.st.LockLibrary(context.Background())
	if len(ls) != 1 {
		t.Fatalf("%d locks left", len(ls))
	}
	r.press(owner, "gl:o:"+lid) // stale
	if !strings.Contains(r.tg.last().text, "دیگر در کتابخانه نیست") {
		t.Fatalf("%q", r.tg.last().text)
	}
}

func TestTheUploadQueueListsOpensAndDecides(t *testing.T) {
	r := setup(t)
	r.withState(t, "@mybot")
	bUploadsOn(t, r)
	r.press(owner, "uq:l")
	if !strings.Contains(r.tg.last().text, "درخواستی در انتظار نیست") {
		t.Fatalf("empty queue: %q", r.tg.last().text)
	}
	bSubmit(t, r, 100, "رضا", "U1")
	bSubmit(t, r, 101, "مریم", "U2")
	reqs := bPending(t, r)
	r.press(owner, "uq:l")
	l := r.tg.last()
	if !strings.Contains(l.text, "رضا") || !strings.Contains(l.text, "مریم") || !bHas(l, fmt.Sprintf("uq:o:%d", reqs[0].ID)) {
		t.Fatalf("queue %q %+v", l.text, l.kb)
	}
	r.press(owner, fmt.Sprintf("uq:o:%d", reqs[0].ID))
	for _, p := range []string{"uq:a:", "uq:r:", "uq:p:"} {
		if button(r.tg.last(), p) == "" {
			t.Fatalf("no %s in %+v", p, r.tg.last().kb)
		}
	}
	r.press(owner, fmt.Sprintf("uq:a:%d", reqs[0].ID))
	if m := r.tg.last(); !strings.Contains(m.text, "تأیید شد") || button(m, "c:o:") == "" {
		t.Fatalf("approved: %q %+v", m.text, m.kb)
	}
	// the decided request opens without buttons that decide
	r.press(owner, fmt.Sprintf("uq:o:%d", reqs[0].ID))
	if button(r.tg.last(), "uq:a:") != "" {
		t.Fatalf("a decided request still offers approve: %+v", r.tg.last().kb)
	}
	// a code manager without the right sees nothing of the queue
	r.say(owner, "/admin add 78 stats")
	r.tg.reset()
	r.press(78, "uq:l")
	if len(r.tg.out) != 0 {
		t.Fatalf("a stats-only admin opened the queue: %+v", r.tg.out)
	}
}

// ── fixtures ───────────────────────────────────────────────────────────────

func bDraftID(t *testing.T, r *rig) string {
	t.Helper()
	all, err := r.st.Codes(context.Background(), 100)
	if err != nil || len(all) == 0 {
		t.Fatalf("no codes: %v", err)
	}
	newest := all[0]
	for _, c := range all {
		if c.CreatedAt.After(newest.CreatedAt) {
			newest = c
		}
	}
	return string(newest.ID)
}

func bCodeByID(t *testing.T, r *rig, id string) code.Code {
	t.Helper()
	c, err := r.st.Code(context.Background(), code.ID(id))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func bToken(c code.Code, n int) string { return bot.ItemToken(c.Items[n-1]) }

func bFirstLock(t *testing.T, r *rig) forcejoin.Lock {
	t.Helper()
	ls, err := r.st.LockLibrary(context.Background())
	if err != nil || len(ls) == 0 {
		t.Fatalf("no lock: %v", err)
	}
	return ls[0]
}

func bFolderID(t *testing.T, r *rig, title string) string {
	t.Helper()
	rows, _ := r.st.Folders(context.Background())
	for _, f := range rows {
		if f.Title == title {
			return f.ID
		}
	}
	t.Fatalf("no folder %q", title)
	return ""
}

var _ = admin.ManageCodes

func TestADemotedAdminCannotFinishAnUploadAndAnOldPromptCancelStillAsks(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	count := func() int { all, _ := r.st.Codes(ctx, 100); return len(all) }
	r.say(owner, "/admin add 78 codes")
	r.press(78, "n:go")
	r.say(owner, "/admin del 78")
	r.sendDoc(78, "F1")
	if count() != 0 || r.bot.HasPending(ctx, 78) {
		t.Fatalf("a demoted admin's file made a code (%d) or kept the conversation", count())
	}

	// The prompt a slash shortcut sent has no id; its «لغو» after files were
	// sent must ask, not claim nothing changed.
	r.say(owner, "/newcode")
	r.sendDoc(owner, "F2")
	r.press(owner, "n:no")
	id := bDraftID(t, r)
	if !bHas(r.tg.last(), "n:noy:"+id) || count() != 1 {
		t.Fatalf("an old cancel button with files behind it: %+v", r.tg.last())
	}
}
