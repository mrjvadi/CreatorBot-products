package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui"
)

// The kit's own screens and its bot-side pieces (Render, the typed input, the
// stale answer). Every package's tests copy this shape.

var demoSaved string

// zkOrigin is the screen a typed input returns to: a page with a value button.
func zkOrigin(title string) ui.Screen {
	if title == "" {
		title = "ندارد"
	}
	p := ui.NewPage("🗂", "کد نمونه").Field("عنوان", ui.Esc(title)).Hint("برای تغییر، دکمه‌اش را بزنید.")
	var s ui.Screen
	s.Text = p.String()
	s.Add(ui.Value("✏️", "عنوان", ui.Esc(title), "zk:ask"))
	s.Add(ui.Nav("")...)
	return s
}

var demoInput = bot.RegisterInput("kit_demo", bot.InputSpec{
	Perm: admin.ManageCodes,
	Prompt: func(map[string]string) ui.Screen {
		return ui.Prompt("عنوان", "عنوانِ کد را بنویسید.", "بستهٔ تابستان", ui.InputCancel)
	},
	Handle: func(_ context.Context, _ *bot.Bot, in bot.InputCtx) bot.InputResult {
		if in.Text == "" {
			return bot.InputResult{Err: "عنوان نمی‌تواند خالی باشد."}
		}
		demoSaved = in.Text
		s := zkOrigin(in.Text)
		return bot.InputResult{Done: &s}
	},
})

func init() {
	// a test-only route standing in for a package's menu
	bot.RegisterCallback("zk:", bot.Callback{Perm: admin.ManageCodes, Run: func(ctx context.Context, b *bot.Bot, c bot.CallbackCtx) bot.CallbackAnswer {
		switch c.Arg {
		case "ask":
			b.AskInput(ctx, demoInput, c.Chat, c.User, c.MessageID, "zk:o", nil)
		default:
			b.Render(ctx, c.Chat, c.MessageID, zkOrigin(demoSaved))
		}
		return bot.CallbackAnswer{}
	}})

	RegisterFlow(Flow{Section: "kit", Name: "gallery", Run: func(t *testing.T, h *Harness) {
		// a code page: copy + share, values, toggles, nav
		link := "https://t.me/mybot?start=aqx7k2"
		code := ui.NewPage("🗂", "صفحهٔ کد").
			Field("کد", ui.Code("summer-pack")).
			Text(ui.Status(ui.DotActive, "فعال")+" · 3 فایل").
			FieldText("عنوان", "بستهٔ تابستان").
			Field("دریافت", "24 بار").
			Blank().Line("لینک:").Line(ui.Code(link)).
			Hint("برای تغییر هر مورد، دکمه‌اش را بزنید.")
		var s ui.Screen
		s.Text = code.String()
		s.Add(ui.CopyBtn("📋 کپی لینک", link).Styled(ui.StylePrimary), ui.Link("📤 اشتراک‌گذاری", "https://t.me/share/url?url="+link))
		s.Add(ui.Toggle("🛡", "محافظت", true, ui.D("c", "t", "c0123456789abcdef", "pr")), ui.Value("⏱", "حذف خودکار", ui.Minutes(1), ui.D("c", "p", "c0123456789abcdef", "ad")))
		s.Add(ui.Nav("c:l:all:0")...)
		h.Render(s)

		// a numbered list with chips and a pager
		l := ui.NewPage("🗂", "کدها").Text(ui.PageOf(0, 4) + " · " + ui.Int(28) + " کد").Blank()
		for i := 1; i <= 8; i++ {
			l.Line(string(rune('0'+i)) + ". " + ui.Code("code-"+string(rune('a'+i))))
		}
		var ls ui.Screen
		ls.Text = l.String()
		ls.AddRows(ui.NumberChips(8, func(i int) string { return ui.D("c", "o", "c"+string(rune('a'+i))) })...)
		ls.Add(ui.Pager(0, 4, "c:l:all:")...)
		ls.Add(ui.Nav("a:h")...)
		h.Render(ls)

		// a picker with selected chip
		pk := ui.NewPage("⏱", "حذف خودکار").Blank().Text("بعد از دریافت، فایل‌ها از چتِ کاربر پاک می‌شوند.")
		var ps ui.Screen
		ps.Text = pk.String()
		ps.AddRows(ui.ChipRows(3, ui.Chip("خاموش", false, "c:s:c1:ad:0"), ui.Chip("1 دقیقه", true, "c:s:c1:ad:1"), ui.Chip("5 دقیقه", false, "c:s:c1:ad:5"))...)
		ps.Add(ui.Nav("c:o:c1")...)
		h.Render(ps)

		// confirmations
		h.Render(ui.ConfirmDanger("🗑", "حذف کد", "کد "+ui.Code("summer-pack")+" با 3 فایل پاک می‌شود.", "این کار برگشت‌پذیر نیست.", "🗑 بله، حذف شود", "c:xy:c1", "c:o:c1"))
		h.Render(ui.ConfirmSuccess("📣", "آمادهٔ ارسال", "برای 1240 کاربر.", "", "✅ ارسال برای همه", "bc:go:3", "bc:no:3"))

		// prompts: plain and with a wrong-input note
		p := ui.Prompt("نام کد", "نامِ تازهٔ کد را بنویسید؛ حرف انگلیسی، عدد، - و _", "summer-pack", "")
		h.Render(p)
		h.Render(p.WithNote("نام کد فقط حرف انگلیسی، عدد، - و _ دارد؛ تا 64 نویسه."))
	}})

	RegisterFlow(Flow{Section: "kit", Name: "typed input", Run: func(t *testing.T, h *Harness) {
		h.Press(owner, "zk:ask")      // the menu becomes the prompt
		h.Say(owner, " ")             // empty answer: same prompt, with the note
		h.Say(owner, "بستهٔ تابستان") // done: the menu returns with the new value
		h.Press(owner, "zk:ask")
		h.Press(owner, "in:c") // cancel: back to the menu
	}})
}

func TestAskInputLifecycle(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	demoSaved = ""

	r.press(owner, "zk:ask")
	last := r.tg.last()
	if !strings.HasPrefix(last.text, "[edit] <b>✏️ عنوان</b>") || last.kb == nil || last.kb.InlineKeyboard[0][0].CallbackData != ui.InputCancel {
		t.Fatalf("the menu message must become the prompt: %+v", last)
	}
	if !r.bot.HasPending(ctx, owner) {
		t.Fatal("no pending input")
	}

	// a wrong answer re-shows the prompt with the problem, and keeps waiting
	r.tg.reset()
	r.say(owner, " ")
	last = r.tg.last()
	if !strings.Contains(last.text, "⚠️ عنوان نمی‌تواند خالی باشد.") || !strings.Contains(last.text, "مثال:") || !strings.HasPrefix(last.text, "[edit] ") {
		t.Fatalf("got %q", last.text)
	}
	if !r.bot.HasPending(ctx, owner) || demoSaved != "" || len(r.tg.deleted) != 0 {
		t.Fatalf("still waiting, nothing saved, answer kept: %v %q %v", r.bot.HasPending(ctx, owner), demoSaved, r.tg.deleted)
	}

	// a good answer: saved, the answer deleted, the menu edited with the value
	r.tg.reset()
	r.say(owner, "  بستهٔ تابستان ")
	last = r.tg.last()
	if demoSaved != "بستهٔ تابستان" || !strings.HasPrefix(last.text, "[edit] <b>🗂 کد نمونه</b>") || !strings.Contains(last.text, "بستهٔ تابستان") {
		t.Fatalf("saved %q, shown %q", demoSaved, last.text)
	}
	if r.bot.HasPending(ctx, owner) || len(r.tg.deleted) != 1 {
		t.Fatalf("pending %v, deleted %v", r.bot.HasPending(ctx, owner), r.tg.deleted)
	}
}

func TestInputCancelButtonGoesBackAndStopsListening(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	demoSaved = "قبلی"
	r.press(owner, "zk:ask")
	r.tg.reset()
	r.press(owner, "in:c")
	last := r.tg.last()
	if !strings.HasPrefix(last.text, "[edit] <b>🗂 کد نمونه</b>") || !strings.Contains(last.text, "قبلی") {
		t.Fatalf("cancel must return to the screen the input came from: %q", last.text)
	}
	if r.bot.HasPending(ctx, owner) {
		t.Fatal("cancel left the input pending")
	}
	// the next message is an ordinary one now, not an answer
	r.tg.reset()
	r.say(owner, "چیز دیگری")
	if demoSaved != "قبلی" {
		t.Fatalf("a message after cancel was taken as the answer: %q", demoSaved)
	}

	// no origin recorded (input opened by a command): a cancelled note with home
	r.tg.reset()
	r.bot.AskInput(ctx, demoInput, owner, owner, 0, "", nil)
	r.press(owner, "in:c")
	last = r.tg.last()
	if !strings.Contains(last.text, ui.CancelledText) || last.kb == nil || last.kb.InlineKeyboard[0][0].CallbackData != ui.HomeData {
		t.Fatalf("got %+v", last)
	}
	// /cancel also ends it
	r.bot.AskInput(ctx, demoInput, owner, owner, 0, "", nil)
	r.say(owner, "/cancel")
	if r.bot.HasPending(ctx, owner) {
		t.Fatal("/cancel left the input pending")
	}
}

func TestInputIsDroppedWhenThePermissionIsGone(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	demoSaved = ""
	r.bot.AskInput(ctx, demoInput, user, user, 0, "", nil) // user 42 is not an admin
	r.say(user, "عنوان من")
	if demoSaved != "" {
		t.Fatalf("a non-admin's answer was saved: %q", demoSaved)
	}
	if r.bot.HasPending(ctx, user) {
		t.Fatal("the input must be dropped")
	}
}

func TestRenderEditsThenSendsAndReturnsTheMessageID(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	s := ui.Screen{Text: "<b>🏠 خانه</b>"}
	if id := r.bot.Render(ctx, owner, 7, s); id != 7 {
		t.Errorf("an edit keeps its message id, got %d", id)
	}
	if id := r.bot.Render(ctx, owner, 0, s); id == 0 || id == 7 {
		t.Errorf("a new message gets its own id, got %d", id)
	}
	// ui.Render is the same through the Replier interface
	r.tg.reset()
	ui.Render(ctx, r.bot, owner, 9, s)
	if l := r.tg.last(); l.text != "[edit] <b>🏠 خانه</b>" {
		t.Errorf("%+v", l)
	}
}

func TestStaleButtonAnswer(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	q := func(from int64) *tg.CallbackQuery {
		return &tg.CallbackQuery{ID: "q", From: tg.User{ID: from}, Data: "zz:old",
			Message: &tg.Message{MessageID: 7, Chat: tg.Chat{ID: from, Type: "private"}}}
	}

	// an admin: the alert toast, and (once registered) a fresh home. Package A
	// registers the real one; this part runs with none to show the toast alone.
	noHome := bot.SetStaleHomeForTest(nil)
	r.bot.AnswerStale(ctx, q(owner))
	if a := r.tg.answers[len(r.tg.answers)-1]; a.text != ui.StaleToast || !a.alert {
		t.Errorf("answer = %+v", a)
	}
	if len(r.tg.out) != 0 {
		t.Errorf("no home registered, nothing more to send: %+v", r.tg.out)
	}
	noHome()
	restore := bot.SetStaleHomeForTest(func(context.Context, *bot.Bot, admin.Admin) ui.Screen {
		return ui.Screen{Text: "<b>🏠 مدیریت ربات</b>"}
	})
	defer restore()
	r.bot.AnswerStale(ctx, q(owner))
	if l := r.tg.last(); l.chat != owner || l.text != "<b>🏠 مدیریت ربات</b>" {
		t.Errorf("an admin gets a new home message: %+v", l)
	}

	// an ordinary user: silent, no message
	r.tg.reset()
	r.bot.AnswerStale(ctx, q(user))
	if a := r.tg.answers[len(r.tg.answers)-1]; a.text != "" || a.alert {
		t.Errorf("a user must get a silent answer, got %+v", a)
	}
	if len(r.tg.out) != 0 {
		t.Errorf("a user must get no message: %+v", r.tg.out)
	}
}

// Decision 9 of the redesign: callbacks carry code.ID, never the slug. This
// pins the id's length and alphabet so every button built from it fits.
func TestACodeIDAlwaysFitsInCallbackData(t *testing.T) {
	r := setup(t)
	r.build(t, strings.Repeat("a", 64)) // the longest possible slug
	c := r.code(t, strings.Repeat("a", 64))
	id := string(c.ID)
	if !ui.ValidArg(id) || len(id) > 18 {
		t.Fatalf("code id %q is not a short callback argument", id)
	}
	data, err := ui.Data("c", "s", id, "ad", "1440")
	if err != nil || len(data) > ui.MaxData {
		t.Fatalf("%q %v", data, err)
	}
}
