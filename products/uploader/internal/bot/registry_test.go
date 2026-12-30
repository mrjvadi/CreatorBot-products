package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/store"
)

func storeBroadcast(text string) store.Broadcast {
	return store.Broadcast{Text: text, CreatedBy: owner}
}

func mustPanic(t *testing.T, what string, f func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Errorf("%s must panic", what)
		}
	}()
	f()
}

// A registry that is never touched must change nothing, and a bad
// registration must fail at start-up, not silently shadow another one.
func TestRegistriesRefuseDuplicatesAndMalformedEntries(t *testing.T) {
	run := func(context.Context, *bot.Bot, bot.CmdContext) string { return "x" }
	bot.RegisterCommand("regtest_dup", bot.Command{Public: true, Run: run})
	mustPanic(t, "a duplicate command", func() { bot.RegisterCommand("regtest_dup", bot.Command{Public: true, Run: run}) })
	for _, legacy := range []string{"start", "help", "cancel", "newcode", "broadcast", "ban", "info"} {
		mustPanic(t, "shadowing /"+legacy, func() { bot.RegisterCommand(legacy, bot.Command{Public: true, Run: run}) })
	}
	mustPanic(t, "a command with no permission and not public", func() { bot.RegisterCommand("regtest_noperm", bot.Command{Run: run}) })
	mustPanic(t, "an uppercase command", func() { bot.RegisterCommand("Regtest", bot.Command{Public: true, Run: run}) })
	mustPanic(t, "a command with no Run", func() { bot.RegisterCommand("regtest_norun", bot.Command{Public: true}) })

	cb := bot.Callback{Run: func(context.Context, *bot.Bot, bot.CallbackCtx) bot.CallbackAnswer { return bot.CallbackAnswer{} }}
	bot.RegisterCallback("regdup:", cb)
	mustPanic(t, "a duplicate callback prefix", func() { bot.RegisterCallback("regdup:", cb) })
	mustPanic(t, "the core's check: prefix", func() { bot.RegisterCallback("check:", cb) })
	mustPanic(t, "a prefix without a colon", func() { bot.RegisterCallback("nocolon", cb) })

	bot.RegisterPendingForTest("regtest_dup_kind", func(context.Context, *bot.Bot, *tg.Message, map[string]string) bool { return true })
	mustPanic(t, "a duplicate pending kind", func() {
		bot.RegisterPendingForTest("regtest_dup_kind", func(context.Context, *bot.Bot, *tg.Message, map[string]string) bool { return true })
	})
	mustPanic(t, "an update handler with no kinds", func() {
		bot.RegisterUpdateHandler(bot.UpdateHandler{Name: "regtest_nokinds", Run: func(context.Context, *bot.Bot, tg.Update) bool { return true }})
	})
}

func TestOnlyRegisteredHandlersAddUpdateKinds(t *testing.T) {
	// chat_member, my_chat_member and message_reaction are requested only
	// when something registered to handle them. The core's three come first,
	// and every extra kind is one a lane registered a handler for (Lane C:
	// the lock library's chat_member and my_chat_member).
	got := bot.AllowedUpdates()
	if len(got) < 3 || strings.Join(got[:3], ",") != "message,callback_query,inline_query" {
		t.Fatalf("the default kinds must come first: %v", got)
	}
	known := map[string]bool{"chat_member": true, "my_chat_member": true, "message_reaction": true, "pre_checkout_query": true, /* Lane P: Stars */
		"chat_join_request": true /* join requests on a lock */}
	for _, k := range got[3:] {
		if !known[k] {
			t.Fatalf("allowed_updates grew without a handler: %s in %v", k, got)
		}
	}
}

func TestACommandInTheTableIsRoutedAndGuarded(t *testing.T) {
	r := setup(t)
	bot.RegisterCommand("regtest_hello", bot.Command{Perm: admin.ManageCodes, Run: func(_ context.Context, _ *bot.Bot, c bot.CmdContext) string {
		return "hello " + strings.Join(c.Args, "+") + "|" + c.Rest
	}})
	bot.RegisterCommand("regtest_pub", bot.Command{Public: true, Run: func(context.Context, *bot.Bot, bot.CmdContext) string { return "" }})

	r.say(owner, "/regtest_hello a b")
	if got := r.tg.last().text; got != "hello a+b|a b" {
		t.Fatalf("admin: %q", got)
	}
	r.say(user, "/regtest_hello a")
	if got := r.tg.last().text; got != "این دستور را نمی‌شناسم." {
		t.Fatalf("a stranger must get the unknown-command answer, got %q", got)
	}
	r.tg.reset()
	r.say(user, "/regtest_pub")
	if r.tg.last().text != "" {
		t.Fatal("an empty return means the command replied itself: nothing more is sent")
	}
}

func TestACallbackRouteRunsWithItsArgumentAndPermission(t *testing.T) {
	r := setup(t)
	var seen string
	bot.RegisterCallback("regcb:", bot.Callback{Perm: admin.ManageCodes, Run: func(_ context.Context, _ *bot.Bot, c bot.CallbackCtx) bot.CallbackAnswer {
		seen = c.Arg
		return bot.CallbackAnswer{}
	}})
	press := func(from int64) {
		r.bot.Handle(context.Background(), tg.Update{CallbackQuery: &tg.CallbackQuery{
			ID: "q", From: tg.User{ID: from}, Data: "regcb:42:x",
			Message: &tg.Message{MessageID: 5, Chat: tg.Chat{ID: from, Type: "private"}},
		}})
	}
	press(user)
	if seen != "" {
		t.Fatal("a non-admin ran an admin route")
	}
	press(owner)
	if seen != "42:x" {
		t.Fatalf("argument %q", seen)
	}
}

func TestAMessageHookConsumesBeforeRedeem(t *testing.T) {
	r := setup(t)
	bot.RegisterMessageHook(bot.MessageHook{Name: "regtest_hook", Order: 10, Run: func(_ context.Context, b *bot.Bot, m *tg.Message) bool {
		return m.Text == "regtest-secret-word"
	}})
	r.tg.reset()
	r.say(user, "regtest-secret-word")
	if r.tg.last().text != "" {
		t.Fatalf("the hook must have consumed it, the bot said %q", r.tg.last().text)
	}
	r.say(user, "no-such-code-here")
	if !strings.Contains(r.tg.last().text, "پیدا نشد") {
		t.Fatalf("other text still reaches redeem: %q", r.tg.last().text)
	}
}

func TestARegisteredPendingKindCarriesDataAndClaimsTheNextMessage(t *testing.T) {
	r := setup(t)
	var got map[string]string
	bot.RegisterPendingForTest("regtest_wait", func(_ context.Context, _ *bot.Bot, m *tg.Message, data map[string]string) bool {
		got = data
		return m.Text == "claimed"
	})
	r.bot.SetPendingByName(context.Background(), user, "regtest_wait", map[string]string{"slug": "abc", "n": "7"})
	r.say(user, "claimed")
	if got["slug"] != "abc" || got["n"] != "7" {
		t.Fatalf("data lost: %+v", got)
	}
}

func TestThePipelineRunsLaneStepsInOrder(t *testing.T) {
	r := setup(t)
	var order []string
	bot.RegisterDeliveryStep(bot.DeliveryStep{Name: "regtest_after", Stage: bot.StageAfter, Order: 500, Run: func(_ context.Context, _ *bot.Bot, d *bot.Delivery) {
		if d.Code.Slug == "pipe" {
			order = append(order, "after")
		}
	}})
	bot.RegisterDeliveryStep(bot.DeliveryStep{Name: "regtest_before", Stage: bot.StageBefore, Order: 0, Run: func(_ context.Context, _ *bot.Bot, d *bot.Delivery) {
		if d.Code.Slug == "pipe" {
			order = append(order, "before")
		}
	}})
	bot.RegisterDeliveryStep(bot.DeliveryStep{Name: "regtest_skip", Stage: bot.StageBefore, Order: 1, Run: func(_ context.Context, _ *bot.Bot, d *bot.Delivery) {
		d.Skip = d.Code.Slug == "pipe-skip"
	}})
	for _, slug := range []string{"pipe", "pipe-skip"} {
		c, _ := code.New(code.ID("id-"+slug), code.Slug(slug), slug, owner, r.now)
		c, _ = c.WithItem(code.Item{Kind: code.KindDocument, FileID: "F" + slug, FileUniqueID: "U", TokenFingerprint: fp}, r.now)
		if err := r.st.SaveCode(context.Background(), c); err != nil {
			t.Fatal(err)
		}
	}
	r.say(user, "pipe")
	if strings.Join(order, ",") != "before,after" || len(r.tg.files()) != 1 {
		t.Fatalf("steps ran %v, files %v", order, r.tg.files())
	}
	r.tg.reset()
	r.say(user, "pipe-skip")
	if len(r.tg.files()) != 0 {
		t.Fatalf("a step that sets Skip must stop the delivery: %v", r.tg.files())
	}
}

func TestAdminAddCanGrantUsersAndInfoEscapesTheTitle(t *testing.T) {
	r := setup(t)
	r.say(owner, "/admin add 555 codes users")
	a, err := r.st.Admin(context.Background(), 555)
	if err != nil || !a.Perms.ManageUsers || !a.Perms.ManageCodes {
		t.Fatalf("users must be grantable from the bot: %+v %v", a, err)
	}
	c, _ := code.New("t1", "titled", "a <b> & c", owner, r.now)
	if err := r.st.SaveCode(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	r.say(owner, "/info titled")
	if got := r.tg.last().text; !strings.Contains(got, "a &lt;b&gt; &amp; c") {
		t.Fatalf("/info must escape the title for HTML: %q", got)
	}
}

func TestABroadcastSendsAdminTextAsTyped(t *testing.T) {
	r := setup(t)
	r.say(user, "hi") // the user exists now
	if _, err := r.st.CreateBroadcast(context.Background(), storeBroadcast("1 < 2 & 3")); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.bot.RunOneBroadcast(context.Background())
	if got := r.tg.last().text; got != "1 &lt; 2 &amp; 3" {
		t.Fatalf("plain text must be escaped before an HTML-parsing send, got %q", got)
	}
}
