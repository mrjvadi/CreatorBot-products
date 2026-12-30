package bot_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/runreport"
)

func (r *rig) off(keys ...string) {
	for _, k := range keys {
		r.setting("feature."+k, "0")
	}
}

func (r *rig) lastSays(part string) bool { return strings.Contains(r.tg.last().text, part) }

// presses is the callback data of the last message's buttons.
func (r *rig) presses() []string {
	var out []string
	if kb := r.tg.last().kb; kb != nil {
		for _, row := range kb.InlineKeyboard {
			for _, b := range row {
				out = append(out, b.CallbackData)
			}
		}
	}
	return out
}

func TestAPausedBotTellsUsersAndStillServesItsAdmins(t *testing.T) {
	r := setup(t)
	r.off("bot")
	for _, send := range []func(){
		func() { r.start(alice, r.code.Code) }, func() { r.say(alice, "/start") }, func() { r.say(alice, "/help") },
		func() { r.press(alice, "ck:"+r.code.Code) }, func() { r.press(alice, "rb:"+r.code.Code) },
	} {
		send()
		if !r.lastSays("متوقف") || r.gotTicket() {
			t.Fatal(r.tg.last().text)
		}
	}
	r.say(owner, "/panel")
	if !r.lastSays("پنل مدیریت") {
		t.Fatal(r.tg.last().text)
	}
}

func TestEachLinkKindSwitchesOffAlone(t *testing.T) {
	r := setup(t)
	r.off("links_external")
	r.start(alice, r.code.Code)
	if !r.gotTicket() {
		t.Fatal("uploader links stay", r.tg.last().text)
	}
	r.off("links_uploader")
	r.start(alice, r.code.Code)
	if r.gotTicket() || !r.lastSays("در دسترس نیست") {
		t.Fatal(r.tg.last().text)
	}
}

func TestWelcomeAndHelpOffSaySo(t *testing.T) {
	r := setup(t)
	r.off("welcome", "help")
	for _, text := range []string{"/start", "/help", "سلام"} {
		r.say(alice, text)
		if !r.lastSays("خاموش است") {
			t.Fatal(text, r.tg.last().text)
		}
	}
}

func TestWithBansOffABannedUserPassesAndWithTheCapOffNobodyWaits(t *testing.T) {
	r := setup(t)
	r.setting("check.rate_per_minute", "1")
	if _, err := r.st.TouchUser(context.Background(), alice); err != nil {
		t.Fatal(err)
	}
	if err := r.st.Ban(context.Background(), alice, owner, ""); err != nil {
		t.Fatal(err)
	}
	r.off("user_bans")
	r.setting("check.rate_per_minute", "0") // what switching the limit off stores
	for range 5 {
		r.start(alice, r.code.Code)
		if !r.gotTicket() {
			t.Fatal(r.tg.last().text)
		}
	}
}

func TestTheDetailsButtonsAreForLockAdminsAndCanBeSwitchedOff(t *testing.T) {
	ctx := context.Background()
	r, x := reporting(t)
	l := r.lock(-1001, "Chan", "https://t.me/chan")
	if err := x.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	run, err := x.Runs.Live(ctx, forcejoin.Subject(l.ID))
	if err != nil {
		t.Fatal(err)
	}
	r.say(owner, "/report")
	if got := r.presses(); len(got) != 1 || got[0] != "rp:"+run.ID {
		t.Fatal(got)
	}
	r.press(owner, "rp:"+run.ID)
	if !r.lastSays(run.ID) || r.presses()[0] != "rl" {
		t.Fatal(r.tg.last().text)
	}
	before := r.tg.count()
	r.press(alice, "rp:"+run.ID)
	r.press(alice, "rl")
	if r.tg.count() != before {
		t.Fatal("a user got a report", r.tg.last().text)
	}
	if err := x.Runs.Share(ctx, run.ID, true); err != nil {
		t.Fatal(err)
	}
	r.off("report_share")
	r.start(alice, "r_"+run.ID)
	if r.lastSays(run.ID) || !r.lastSays("خاموش است") {
		t.Fatal(r.tg.last().text)
	}
	r.off("report_view")
	for _, send := range []func(){func() { r.say(owner, "/report") }, func() { r.say(owner, "/report "+run.ID) },
		func() { r.press(owner, "rp:"+run.ID) }, func() { r.press(owner, "rl") }} {
		send()
		if r.lastSays(run.ID) || !r.lastSays("خاموش است") {
			t.Fatal(r.tg.last().text)
		}
	}
}

func TestLimitsAndLockNoticesSwitchOff(t *testing.T) {
	ctx := context.Background()
	r, x := reporting(t)
	x.Runs.Enforce = func(context.Context) bool { return false }
	l := r.lock(-1001, "Chan", "https://t.me/chan")
	if err := x.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Runs.SetLimits(ctx, forcejoin.Subject(l.ID), runreport.Limits{MaxViewers: 1}); err != nil {
		t.Fatal(err)
	}
	r.start(alice, r.code.Code)
	r.start(alice+1, r.code.Code)
	x.Recorder.Flush(ctx)
	if _, err := x.Runs.Live(ctx, forcejoin.Subject(l.ID)); err != nil {
		t.Fatal("a switched-off cap closed the lock", err)
	}
	r.off("lock_warnings")
	r.member(-1001, 999, "administrator", "kicked", 55)
	if r.told("خارج شده") != 0 {
		t.Fatal("a notice was sent")
	}
}

func TestWithTheMemberBotOffOnlyTheBotsOwnViewDecides(t *testing.T) {
	r := setup(t)
	paired := memberlink.New(memberlink.Config{Own: &fakeTG{members: map[[2]int64]string{{-1, alice}: "member"}}})
	own := memberlink.New(memberlink.Config{Own: r.tg})
	on := true
	s := bot.Switched{Paired: paired, Own: own, On: func(context.Context) bool { return on }}
	in := s.Check(context.Background(), -1, alice).Verdict
	on = false
	if s.Check(context.Background(), -1, alice).Verdict == in {
		t.Fatal("the switch changed nothing")
	}
}
