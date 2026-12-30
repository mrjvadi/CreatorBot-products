package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/bot/ui/uitest"
)

// validateTelegramHTML is the shared validator (internal/bot/ui/uitest): it
// checks text the way Telegram does in parse_mode=HTML and returns "" when it
// is acceptable, otherwise the first problem found.
func validateTelegramHTML(s string) string { return uitest.ValidateHTML(s) }

func TestHTMLValidator(t *testing.T) {
	good := []string{"plain", "<b>x</b> &amp; <code>y</code>", `<a href="https://t.me/x">l</a>`, "a &lt;b&gt; c",
		`<span class="tg-spoiler">s</span>`, "<pre><code class=\"language-go\">x</code></pre>", "«کد»"}
	bad := []string{"/title <کد>", "/x <chat_id>", "<b>open", "<b><i>x</b></i>", "a & b", "a > b", "<script>x</script>",
		"1 < 2", `<span>x</span>`, "</b>", "<b onclick=x>y</b>"}
	for _, g := range good {
		if m := validateTelegramHTML(g); m != "" {
			t.Errorf("%q rejected: %s", g, m)
		}
	}
	for _, b := range bad {
		if validateTelegramHTML(b) == "" {
			t.Errorf("%q accepted", b)
		}
	}
}

// Every command, with no arguments, with junk and with the documented happy
// path, on an empty bot and on one with data. Whatever the bot says must be
// valid Telegram HTML (a 400 "can't parse entities" is a silent admin), and a
// command must say something.
func TestEveryCommandAnswersWithValidHTML(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	check := func(label string, before int) {
		t.Helper()
		r.tg.mu.Lock()
		out := append([]sent(nil), r.tg.out[before:]...)
		r.tg.mu.Unlock()
		if len(out) == 0 {
			t.Errorf("%s: no reply at all", label)
		}
		for _, o := range out {
			if o.file != "" {
				continue
			}
			text := strings.TrimPrefix(o.text, "[edit] ")
			if m := validateTelegramHTML(text); m != "" {
				t.Errorf("%s: invalid HTML (%s) in %q", label, m, text)
			}
		}
	}
	run := func(line string) {
		t.Helper()
		r.tg.mu.Lock()
		before := len(r.tg.out)
		r.tg.mu.Unlock()
		r.say(owner, line)
		check(line, before)
		r.bot.Handle(ctx, tg.Update{Message: &tg.Message{MessageID: 1, From: &tg.User{ID: owner}, Chat: tg.Chat{ID: owner, Type: "private"}, Text: "/cancel"}})
		r.say(owner, "/resume")
	}
	skip := map[string]bool{"done": false}
	names := bot.CommandNames()

	// 1. empty states and the plain forms.
	for _, n := range []string{"codes", "folders", "newest", "popular", "top", "stats", "admins", "slots", "reports", "payments", "audit", "plan", "payset", "paywall", "text", "bc", "folder", "gl", "preview", "storage", "defaults", "warn", "signature", "removelinks", "prefix", "uploads", "backup", "restore", "resetdl", "bulk", "members"} {
		if _, ok := commandKnown(names, n); ok {
			run("/" + n)
		}
	}
	for _, sub := range []string{"/folder ls", "/preview ls", "/gl ls", "/plan ls", "/bc list", "/bc status", "/text list", "/reports all", "/payments all", "/audit 5"} {
		run(sub)
	}

	// 2. no arguments, junk, too many.
	for _, n := range names {
		if skip[n] || n == "start" {
			continue
		}
		run("/" + n)
		run("/" + n + " zz")
		run("/" + n + " zz zz zz")
		run("/" + n + " nosuch 1 2")
		run("/" + n + " abc! <x> & y")
	}

	// 3. documented happy paths, on a bot that has a code.
	r.build(t, "abc")
	happy := []string{
		"/newcode t1 Title", "/info abc", "/title abc New title", "/caption abc 1 hello", "/caption abc 1",
		"/move abc 1 1", "/link abc", "/codes", "/codes abc", "/sendme abc", "/codestats abc", "/delivery abc",
		"/protect abc on", "/protect abc off", "/cap abc 5", "/cap abc 0", "/capabove abc all on", "/cover abc 1 off",
		"/signature on", "/signature text <b>x</b> & y", "/signature off", "/removelinks on", "/removelinks off",
		"/defaults protect on", "/defaults protect off", "/defaults autodel 5", "/defaults autodel 0",
		"/autodel abc 5", "/autodel abc 0", "/warn on", "/warn keep on", "/warn text hi {sec}", "/warn text reset", "/warn reset", "/warn off",
		"/limit abc 3", "/limit abc 0", "/expire abc 2", "/expire abc 0", "/password abc pw", "/password abc off",
		"/enable abc", "/disable abc", "/enable abc", "/prefix zz", "/prefix off", "/rename t1 t2", "/rm abc 9",
		"/setlock -100 https://t.me/x My channel", "/lock abc -100", "/lock abc -100", "/unlock abc -100", "/setlock -100 https://t.me/x X",
		"/gl link https://t.me/x Title", "/gl ls", "/gl on 1", "/gl off 1", "/gl mode 1 optional", "/gl title 1 hello", "/gl url 1 https://t.me/y",
		"/gl cap 1 5", "/gl reset 1", "/gl rm 1", "/gl add @nosuchchannel",
		"/folder new root A", "/folder ls", "/folder rename 1 B", "/folder move abc 1", "/folder rm 1",
		"/plan add 5 IRT 30 Monthly", "/plan ls", "/plan title 1 X", "/plan price 1 6", "/plan days 1 31", "/plan off 1", "/plan on 1",
		"/payset", "/payset card 6037997777777773", "/payset card off", "/payset sandbox on", "/payset sandbox off",
		"/paywall abc 1", "/paywall abc off", "/grant 5 1", "/revoke 5 1", "/refund 1",
		"/preview add -100 chat", "/preview ls", "/preview send abc", "/preview rm -100",
		"/text welcome hello <b>x</b>", "/text welcome", "/text reset welcome", "/welcome hi there", "/welcome",
		"/bc text hello", "/bc code abc", "/bc status", "/bc list", "/bc stop 1", "/bc del 1",
		"/ban 111111", "/unban 111111", "/msg 111111 hello", "/admin add 222 codes", "/admin del 222", "/admins",
		"/offer 0", "/slots", "/stats", "/panel", "/pause", "/resume", "/audit", "/reports", "/payments",
		"/delete t2", "/delete abc", "/resetdl all", "/resetdl 5", "/backup", "/storage", "/storage off",
	}
	for _, line := range happy {
		run(line)
	}
}

func commandKnown(names []string, n string) (string, bool) {
	for _, x := range names {
		if x == n {
			return x, true
		}
	}
	return "", false
}

// rejectingTG answers like Telegram: a 400 for HTML it cannot parse. Plain
// sends (SendMessageOpts) are recorded.
type rejectingTG struct {
	*fakeTG
	plain []string
	kbs   []*tg.InlineKeyboardMarkup
}

func (f *rejectingTG) SendMessage(ctx context.Context, chat int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	if m := validateTelegramHTML(text); m != "" {
		return tg.Message{}, &tg.APIError{Method: "sendMessage", Code: 400, Description: "Bad Request: can't parse entities: " + m}
	}
	return f.fakeTG.SendMessage(ctx, chat, text, kb)
}

func (f *rejectingTG) SendMessageOpts(_ context.Context, _ int64, text string, o tg.SendOpts) (tg.Message, error) {
	f.plain = append(f.plain, text)
	f.kbs = append(f.kbs, o.ReplyMarkup)
	return tg.Message{MessageID: 1}, nil
}
func (f *rejectingTG) SendFileOpts(context.Context, int64, string, string, string, tg.SendOpts) (tg.Message, error) {
	return tg.Message{}, nil
}
func (f *rejectingTG) SendMediaGroupExt(context.Context, int64, []tg.InputMediaExt, bool) ([]tg.Message, error) {
	return nil, nil
}

// A reply Telegram refuses to parse is resent once as plain text, so the
// admin is never left with silence.
func TestARejectedHTMLReplyIsResentAsPlainText(t *testing.T) {
	r := setup(t)
	rt := &rejectingTG{fakeTG: r.tg}
	b, err := bot.New(rt, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot"},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	kb := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{{Text: "ok", CallbackData: "x"}}}}
	b.ReplyForTest(context.Background(), owner, "<b>استفاده</b>: /title <کد> &amp; x", kb)
	if len(rt.plain) != 1 {
		t.Fatalf("expected one plain resend, got %v", rt.plain)
	}
	if got, want := rt.plain[0], "استفاده: /title <کد> & x"; got != want {
		t.Fatalf("plain = %q, want %q", got, want)
	}
	if rt.kbs[0] != kb {
		t.Fatal("the keyboard must survive the resend")
	}
	// A valid reply does not take the plain path.
	b.ReplyForTest(context.Background(), owner, "<b>ok</b>", nil)
	if len(rt.plain) != 1 {
		t.Fatal("a valid reply was resent")
	}
}
