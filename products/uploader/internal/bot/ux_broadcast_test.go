package bot_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

// Package C, broadcasts: compose, preview, confirm, live status, cancel.

const secBC = "C پیام همگانی"

// richBot gives the harness a Telegram that can copy, forward and pin, on the
// same recording fake, so a flow shows what a real broadcast would.
func (r *rig) richBot(t *testing.T) *scripted {
	t.Helper()
	s := &scripted{errs: map[string][]error{}, calls: map[string]int{}}
	e := &tgE{fakeTG: r.tg, s: s}
	b, err := bot.New(e, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	t.Cleanup(bot.NoRetrySlack())
	return s
}

// shown is the text of the newest message, an edit counted as the message it made.
func (r *rig) shown() string { return strings.TrimPrefix(r.tg.last().text, "[edit] ") }

// lastData is the callback data of the first button of the newest message
// whose data starts with prefix.
func (r *rig) lastData(prefix string) string { return button(r.tg.last(), prefix) }

// idOf is the number at the end of callback data like bc:go:12.
func idOf(data string) string { return data[strings.LastIndex(data, ":")+1:] }

func init() {
	run := uitest.Opts{NavExempt: true} // the running screen ends in «توقف ارسال»

	RegisterFlow(Flow{Section: secBC, Name: "نوشتن، پیش‌نمایش و ارسال", Opts: run, Run: func(t *testing.T, h *Harness) {
		h.richBot(t)
		h.users(801, 802)
		h.quiet()
		h.Press(owner, "bc:h")   // S19
		h.Press(owner, "bc:new") // S20: send the message
		h.Say(owner, "سلام به همه")
		id := idOf(h.lastData("bc:go:")) // S21
		h.Press(owner, "bc:pin:"+id)
		h.Press(owner, "bc:ad:"+id) // the picker
		h.Press(owner, "bc:as:"+id+":60")
		h.Press(owner, "bc:btn:"+id) // the button prompt
		h.Say(owner, "کانال ما|https://t.me/mychannel")
		h.Press(owner, "bc:fw:"+id) // forward: the button goes
		h.Press(owner, "bc:fw:"+id) // and back to copy
		h.Press(owner, "bc:go:"+id) // S22
		h.bot.RunOneBroadcast(context.Background())
		h.Press(owner, "bc:del:"+id) // the delete question
		h.Press(owner, "bc:back:"+id)
	}})

	RegisterFlow(Flow{Section: secBC, Name: "ارسال فایل‌های یک کد", Opts: run, Run: func(t *testing.T, h *Harness) {
		h.richBot(t)
		h.users(801)
		h.quiet()
		h.seedCode(t, "pw1", "", func(c *code.Code) { c.Gates.PasswordHash = bytes.Repeat([]byte{1}, 32) })
		h.seedCode(t, "abc", "", nil)
		h.tg.reset()
		h.Press(owner, "bc:code")
		h.Say(owner, "bad code!") // wrong signs
		h.Say(owner, "nothing")   // no such code
		h.Say(owner, "pw1")       // a password code cannot be broadcast
		h.Say(owner, "abc")       // S21 for the code
		h.Press(owner, "bc:no:"+idOf(h.lastData("bc:go:")))
	}})

	RegisterFlow(Flow{Section: secBC, Name: "ارسال‌های قبلی", Opts: run, Run: func(t *testing.T, h *Harness) {
		h.richBot(t)
		h.Press(owner, "bc:list") // none yet
		h.users(801)
		h.quiet()
		h.Press(owner, "bc:new")
		h.Say(owner, "سلام")
		id := idOf(h.lastData("bc:go:"))
		h.Press(owner, "bc:go:"+id)
		h.bot.RunOneBroadcast(context.Background())
		h.Press(owner, "bc:list")
		h.Press(owner, "bc:st:"+id)
	}})

	RegisterFlow(Flow{Section: secBC, Name: "لغو و توقف", Opts: run, Run: func(t *testing.T, h *Harness) {
		h.richBot(t)
		h.users(801)
		h.Press(owner, "bc:new")
		h.Press(owner, "bc:h") // leaving the prompt drops the draft
		h.Press(owner, "bc:new")
		h.Say(owner, "سلام")
		h.Press(owner, "bc:no:"+idOf(h.lastData("bc:go:")))
		h.Press(owner, "bc:new")
		h.Say(owner, "سلام دوباره")
		id := idOf(h.lastData("bc:go:"))
		h.Press(owner, "bc:go:"+id)
		h.Press(owner, "bc:stop:"+id) // stopped before the loop ran
	}})
}

func numID(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("not an id: %q", s)
	}
	return n
}

func TestTheBroadcastPageRunsThroughPreviewOptionsAndStatus(t *testing.T) {
	r := setup(t)
	r.richBot(t)
	ctx := context.Background()
	r.users(801, 802)

	r.press(owner, "bc:h")
	if got := r.shown(); !strings.HasPrefix(got, "<b>📣 پیام همگانی</b>") || !strings.Contains(got, "برای همهٔ 3 کاربر") {
		t.Fatalf("hub = %q", got)
	}
	r.press(owner, "bc:new")
	if got := r.shown(); !strings.HasPrefix(got, "<b>✍️ پیام همگانی</b>") {
		t.Fatalf("ask = %q", got)
	}
	r.say(owner, "سلام به همه")
	id := idOf(r.lastData("bc:go:"))
	bc, err := r.st.Broadcast(ctx, numID(t, id))
	if err != nil || bc.Status != store.BroadcastReady || bc.Kind != store.KindCopy {
		t.Fatalf("draft: %+v %v", bc, err)
	}
	if got := r.shown(); !strings.Contains(got, "آمادهٔ ارسال") || !strings.Contains(got, "برای 3 کاربر") {
		t.Fatalf("preview = %q", got)
	}

	// The options change the draft and redraw the same preview.
	r.press(owner, "bc:pin:"+id)
	r.press(owner, "bc:as:"+id+":60")
	r.say(owner, "x") // an ordinary message is not the button prompt
	r.press(owner, "bc:btn:"+id)
	r.say(owner, "no pipe here")
	if got := r.shown(); !strings.Contains(got, "⚠️") {
		t.Fatalf("a bad button should be explained: %q", got)
	}
	r.say(owner, "کانال ما|https://t.me/mychannel")
	bc, _ = r.st.Broadcast(ctx, numID(t, id))
	if !bc.Pin || bc.AutoDeleteAfter != time.Hour || bc.ButtonTitle != "کانال ما" || bc.ButtonURL != "https://t.me/mychannel" {
		t.Fatalf("options: %+v", bc)
	}
	r.press(owner, "bc:fw:"+id) // forward cannot carry a button: it is dropped
	bc, _ = r.st.Broadcast(ctx, numID(t, id))
	if bc.Kind != store.KindForward || bc.ButtonURL != "" {
		t.Fatalf("forward: %+v", bc)
	}

	r.press(owner, "bc:go:"+id)
	if got := r.shown(); !strings.Contains(got, "در صف ارسال") {
		t.Fatalf("status = %q", got)
	}
	r.bot.RunOneBroadcast(ctx)
	bc, _ = r.st.Broadcast(ctx, numID(t, id))
	if bc.Status != store.BroadcastDone || bc.Sent != 3 {
		t.Fatalf("run: %+v", bc)
	}
	if last := r.tg.last(); !strings.Contains(last.text, "ارسال تمام شد") || !strings.Contains(last.text, "3 از 3") {
		t.Fatalf("final status = %+v", last)
	}
}

func TestOnlyABroadcasterOpensTheBroadcastPage(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	const helper = int64(5005)
	r.say(helper, "hi")
	r.tg.reset()
	for _, data := range []string{"bc:h", "bc:new", "bc:list", "bc:go:1", "bc:pin:1"} {
		r.press(helper, data) // not an admin
	}
	if len(r.tg.out) != 0 {
		t.Fatalf("a stranger got an answer: %+v", r.tg.out)
	}
	// An admin without the broadcast permission is ignored the same way.
	r.say(owner, "/admin add 5006 codes")
	r.tg.reset()
	r.press(5006, "bc:h")
	r.press(5006, "bc:new")
	if len(r.tg.out) != 0 {
		t.Fatalf("an admin without broadcast got an answer: %+v", r.tg.out)
	}
	if list, _ := r.st.Broadcasts(ctx, 5); len(list) != 0 {
		t.Fatalf("a draft was made without the permission: %+v", list)
	}
}

func TestTheOldBroadcastCommandsOpenThePageWithoutArguments(t *testing.T) {
	r := setup(t)
	r.say(owner, "/bc")
	if got := r.shown(); !strings.HasPrefix(got, "<b>📣 پیام همگانی</b>") {
		t.Fatalf("/bc = %q", got)
	}
	r.tg.reset()
	r.say(owner, "/broadcast")
	if got := r.shown(); !strings.HasPrefix(got, "<b>📣 پیام همگانی</b>") {
		t.Fatalf("/broadcast = %q", got)
	}
	r.tg.reset()
	r.say(owner, "/bc list")
	if got := r.shown(); !strings.HasPrefix(got, "<b>🕘 ارسال‌های قبلی</b>") {
		t.Fatalf("/bc list = %q", got)
	}
}

func TestACancelDuringTheMessagePromptLeavesNothingWaiting(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.press(owner, "bc:new")
	list, _ := r.st.Broadcasts(ctx, 5)
	if len(list) != 1 || list[0].Status != store.BroadcastAwaiting {
		t.Fatalf("draft: %+v", list)
	}
	r.press(owner, "bc:no:"+strconv.FormatInt(list[0].ID, 10))
	if got := r.shown(); !strings.Contains(got, "انصراف داده شد") {
		t.Fatalf("cancel = %q", got)
	}
	// The next thing the owner sends is an ordinary message again.
	r.tg.reset()
	r.say(owner, "سلام")
	list, _ = r.st.Broadcasts(ctx, 5)
	if len(list) != 1 || list[0].Status != store.BroadcastCancelled {
		t.Fatalf("after cancel: %+v", list)
	}
}

func TestAStaleBroadcastButtonSaysSo(t *testing.T) {
	r := setup(t)
	r.press(owner, "bc:go:999999")
	if a := r.tg.answers[len(r.tg.answers)-1]; !a.alert {
		t.Fatalf("a stale confirm must answer with an alert: %+v", a)
	}
	r.press(owner, "bc:pin:999999")
	if got := r.shown(); !strings.Contains(got, "دیگر باز نیست") {
		t.Fatalf("stale option = %q", got)
	}
}
