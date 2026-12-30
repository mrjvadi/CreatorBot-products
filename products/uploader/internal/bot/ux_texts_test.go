package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/uploader/internal/texts"
)

// Package C, the texts editor (S23) and the migration rule of spec section 7:
// a stored override is never read-modified-written by the bot.

const secTX = "C متن‌ها"

func init() {
	RegisterFlow(Flow{Section: secTX, Name: "فهرست و یک متن", Run: func(t *testing.T, h *Harness) {
		h.Press(owner, "tx:l:0")
		h.Press(owner, "tx:l:1")
		h.Press(owner, "tx:o:text.not_found")
		h.Press(owner, "tx:i:text.not_found")
		h.Say(owner, "یک {time} اشتباه")        // a placeholder this message does not have
		h.Say(owner, "⚠️ این کد را نمی‌شناسم.") // saved
		h.Press(owner, "tx:rs:text.not_found")
		h.Press(owner, "tx:o:text.locked") // a message with a placeholder
		h.Press(owner, "tx:o:welcome")
	}})

	RegisterFlow(Flow{Section: secTX, Name: "منوی کاربر", Run: func(t *testing.T, h *Harness) {
		h.Press(owner, "tx:menu")
		h.Press(owner, "tx:mt:menu")
		h.Press(owner, "tx:mt:newest")
		h.Press(owner, "tx:i:menu.help.label")
		h.Say(owner, "🔍 جستجو") // the same name as another button
		h.Say(owner, "کمک")
	}})

	RegisterFlow(Flow{Section: secTX, Name: "ویژگی‌ها", Run: func(t *testing.T, h *Harness) {
		h.Press(owner, "tx:ft")
		h.Press(owner, "tx:ts:buttons.like")
		h.Press(owner, "tx:i:spam.delay_s")
		h.Say(owner, "x")
		h.Say(owner, "۵")
		h.Press(owner, "tx:i:start.buttons")
		h.Say(owner, "بدون لینک")
		h.Say(owner, "سایت ما|https://example.com")
	}})
}

func TestTheTextsEditorWritesThroughTheSameCheckAsThePanel(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.press(owner, "tx:o:text.not_found")
	if got := r.shown(); !strings.HasPrefix(got, "<b>✏️ کد پیدا نشد</b>") || !strings.Contains(got, "فعلی: پیش‌فرض") {
		t.Fatalf("item = %q", got)
	}
	r.press(owner, "tx:i:text.not_found")
	r.say(owner, "این کد نیست {time}") // refused: no such placeholder
	if v, _ := r.st.Setting(ctx, texts.KeyNotFound); v != "" {
		t.Fatalf("a refused text was stored: %q", v)
	}
	if got := r.shown(); !strings.Contains(got, "⚠️") {
		t.Fatalf("the refusal should be explained in place: %q", got)
	}
	r.say(owner, "این کد نیست")
	if v, _ := r.st.Setting(ctx, texts.KeyNotFound); v != "این کد نیست" {
		t.Fatalf("stored %q", v)
	}
	if got := r.shown(); !strings.Contains(got, "فعلی: ویرایش‌شده") || !strings.Contains(got, "پیش‌فرض: «") {
		t.Fatalf("after saving = %q", got)
	}
	// the user sees it, as written
	r.say(user, "nothing-here")
	if got := r.shown(); got != "این کد نیست" {
		t.Fatalf("user sees %q", got)
	}
	r.press(owner, "tx:rs:text.not_found")
	if v, _ := r.st.Setting(ctx, texts.KeyNotFound); v != "" {
		t.Fatalf("reset left %q", v)
	}
	r.say(user, "nothing-here")
	if got := r.shown(); !strings.HasPrefix(got, "<b>⚠️ کدی با این نام پیدا نشد</b>") {
		t.Fatalf("after reset the user sees %q", got)
	}
}

func TestTheTextsEditorNeedsManageSettings(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.say(owner, "/admin add 5006 codes")
	r.tg.reset()
	for _, d := range []string{"tx:l:0", "tx:o:welcome", "tx:i:welcome", "tx:menu", "tx:mt:newest", "tx:ft", "tx:ts:buttons.like", "tx:rs:welcome"} {
		r.press(5006, d)
	}
	r.say(5006, "متن تازه")
	if v, _ := r.st.Setting(ctx, texts.OnKey("newest")); v != "" {
		t.Fatalf("a toggle was written without the permission: %q", v)
	}
	for _, o := range r.tg.out {
		if o.chat == 5006 && strings.Contains(o.text, "ویرایش") {
			t.Fatalf("the editor answered an admin without the permission: %+v", o)
		}
	}
	if r.bot.HasPending(ctx, 5006) {
		t.Fatal("a typed input was left waiting")
	}
}

func TestTheMenuAndFeatureSwitchesWork(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.press(owner, "tx:mt:newest")
	if v, _ := r.st.Setting(ctx, texts.OnKey("newest")); v != "1" {
		t.Fatalf("newest = %q", v)
	}
	r.press(owner, "tx:mt:newest")
	if v, _ := r.st.Setting(ctx, texts.OnKey("newest")); v != "0" {
		t.Fatalf("newest off = %q", v)
	}
	r.press(owner, "tx:ts:buttons.like")
	if v, _ := r.st.Setting(ctx, texts.KeyLike); v != "1" {
		t.Fatalf("like = %q", v)
	}
	// a key that is not a feature switch cannot be flipped through the route
	r.press(owner, "tx:ts:menu.on")
	r.press(owner, "tx:ts:text.help")
	if v, _ := r.st.Setting(ctx, "menu.on"); v != "" {
		t.Fatalf("menu.on = %q", v)
	}
	r.press(owner, "tx:i:spam.delay_s")
	r.say(owner, "x")
	if got := r.shown(); !strings.Contains(got, "⚠️") {
		t.Fatalf("a bad number = %q", got)
	}
	r.say(owner, "۵")
	if v, _ := r.st.Setting(ctx, texts.KeySpamDelay); v != "5" {
		t.Fatalf("spam delay = %q", v)
	}
	// a cancel during the typed input
	r.press(owner, "tx:i:text.help")
	r.press(owner, "in:c")
	r.say(owner, "متن")
	if v, _ := r.st.Setting(ctx, texts.KeyHelp); v != "" {
		t.Fatalf("help = %q after a cancel", v)
	}
}

// TestTextOverridesAreNeverTouched is the migration rule: a renter's stored
// wording is only ever written by the renter (the editor or the panel). The
// bot's own flows, the new screens and a reset of another key leave every
// override exactly as it was.
func TestTextOverridesAreNeverTouched(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.cleanLocks(t)
	mine := map[string]string{"welcome": "خوش آمدید <b>"}
	for _, it := range texts.All() {
		if it.Kind == texts.KindText {
			mine[it.Key] = "متن اختصاصی من برای " + it.Key
		}
	}
	mine[texts.KeyLocked] = "صبر کنید {time}"
	r.set(t, mine)
	snap := func() map[string]string { return r.bot.SettingsForTest(ctx, append(texts.Keys(), "welcome")) }
	before := snap()

	r.seedCode(t, "pw1", "", nil)
	r.seedCode(t, "exp1", "", nil)
	r.say(owner, "/password pw1 1234")
	for _, step := range []func(){
		func() { r.say(user, "/start") },
		func() { r.press(user, "u:h") },
		func() { r.say(user, "nothing-here") },
		func() { r.say(user, "pw1"); r.say(user, "0000") },
		func() { r.press(user, "u:s"); r.say(user, "هیچ چیز") },
		func() {
			r.press(owner, "tx:l:0")
			r.press(owner, "tx:o:text.help")
			r.press(owner, "tx:menu")
			r.press(owner, "tx:ft")
		},
		func() { r.press(owner, "tx:rs:text.help") }, // the one thing that may change
	} {
		step()
	}
	after := snap()
	for k, v := range before {
		switch k {
		case texts.KeyHelp:
			if after[k] != "" {
				t.Errorf("help should have been reset, it is %q", after[k])
			}
		default:
			if after[k] != v {
				t.Errorf("%s: the stored override changed from %q to %q", k, v, after[k])
			}
		}
	}
}

func TestStaleButtonsOfTheNewScreensAreHarmless(t *testing.T) {
	r := setup(t)
	r.sales(t, true)
	r.tg.reset()
	r.press(owner, "pl:o:999999")
	if got := r.shown(); !strings.Contains(got, "دیگر وجود ندارد") {
		t.Fatalf("a deleted plan = %q", got)
	}
	r.press(owner, "pl:po:999999:p")
	if got := r.shown(); !strings.Contains(got, "پیدا نشد") {
		t.Fatalf("a missing payment = %q", got)
	}
	r.press(owner, "tx:o:no.such.key") // falls back to the list
	if got := r.shown(); !strings.HasPrefix(got, "<b>✏️ متن‌ها</b>") {
		t.Fatalf("an unknown key = %q", got)
	}
	n := len(r.tg.out)
	r.press(user, "u:zz") // nothing there: silent
	r.press(user, "pl:zz")
	r.press(owner, "pl:zz")
	if len(r.tg.out) != n {
		t.Fatalf("unknown verbs answered: %+v", r.tg.out[n:])
	}
}

func TestAnAdminWhoLostThePermissionMidInputIsIgnored(t *testing.T) {
	r := setup(t)
	ctx := context.Background()
	r.say(owner, "/admin add 5008 settings")
	r.press(5008, "tx:i:text.help")
	if !r.bot.HasPending(ctx, 5008) {
		t.Fatal("the input should be waiting")
	}
	r.say(owner, "/admin del 5008")
	r.say(5008, "متن تازه برای راهنما")
	if v, _ := r.st.Setting(ctx, texts.KeyHelp); v != "" {
		t.Fatalf("saved after the permission was lost: %q", v)
	}
	if r.bot.HasPending(ctx, 5008) {
		t.Fatal("the dead input should be dropped")
	}
}
