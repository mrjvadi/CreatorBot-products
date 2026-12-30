package bot_test

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/promoplan/promoplantest"
	"github.com/mrjvadi/products/uploader/internal/bot"
	"github.com/mrjvadi/products/uploader/internal/store"
)

const (
	allDays = 0x7f
	adChat  = int64(-500)
	adURL   = "https://t.me/ad1?start=p1b1" // carries the attribution
)

// The rig's clock is 2026-03-01 12:00 UTC, 15:30 in Tehran (minute 930).
func inWindow() []linkv1.Window  { return []linkv1.Window{{Days: allDays, From: 900, To: 1000}} }
func outWindow() []linkv1.Window { return []linkv1.Window{{Days: allDays, From: 0, To: 600}} }

func ad(id, chat int64, prio int, mandatory bool, w []linkv1.Window) linkv1.PlanButton {
	url := fmt.Sprintf("https://t.me/ad%d?start=p%db1", id, id)
	return linkv1.PlanButton{ID: id, ChatID: chat, Title: "Ad" + string(rune('0'+id)), URL: url, Style: linkv1.StylePrimary,
		Mandatory: mandatory, Priority: prio, Windows: w}
}

// withAds rebuilds the bot with a Puller holding one plan of buttons.
func (r *rig) withAds(t *testing.T, validFor time.Duration, buttons ...linkv1.PlanButton) {
	t.Helper()
	plans := promoplantest.New(promoplan.Stored{Provider: strings.Repeat("a", 26), Rev: 1, ValidUntil: r.now.Add(validFor), PulledAt: r.now, Buttons: buttons})
	p := promoplan.New(promoplan.Config{Plans: plans, Now: func() time.Time { return *r.nowRef }})
	if err := p.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	b, err := bot.New(r.tg, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot", Ads: p, BotUsername: upName},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
}

// adURLs is every URL button the bot sent to the user, in order.
func (r *rig) adURLs() []string {
	var out []string
	for _, s := range r.tg.out {
		if s.kb == nil {
			continue
		}
		for _, row := range s.kb.InlineKeyboard {
			for _, b := range row {
				if b.URL != "" {
					out = append(out, b.URL)
				}
			}
		}
	}
	return out
}

func (r *rig) firstAd(t *testing.T) string {
	t.Helper()
	urls := r.adURLs()
	if len(urls) == 0 {
		return ""
	}
	return urls[0]
}

func TestAnAdInsideItsWindowShowsItsButtonAndOutsideItDoesNot(t *testing.T) {
	for name, tc := range map[string]struct {
		w    []linkv1.Window
		want bool
	}{"inside": {inWindow(), true}, "outside": {outWindow(), false}} {
		t.Run(name, func(t *testing.T) {
			r := setup(t)
			r.build(t, "abc")
			r.withAds(t, time.Hour, ad(1, 0, 1, false, tc.w))
			r.say(user, "abc")
			if len(r.tg.files()) != 1 {
				t.Fatalf("an ad never blocks a delivery: %+v", r.tg.last())
			}
			if got := r.firstAd(t) == adURL; got != tc.want {
				t.Fatalf("shown = %v, want %v (%v)", got, tc.want, r.adURLs())
			}
		})
	}
}

func TestAnAdButtonKeepsItsStyleAndItsUrlExactly(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.withAds(t, time.Hour, ad(1, 0, 1, false, inWindow()))
	r.say(user, "abc")
	for _, s := range r.tg.out {
		if s.kb != nil && s.kb.InlineKeyboard[0][0].URL == adURL {
			if s.kb.InlineKeyboard[0][0].Style != linkv1.StylePrimary {
				t.Fatalf("style %q", s.kb.InlineKeyboard[0][0].Style)
			}
			return
		}
	}
	t.Fatal("the ad button was not sent")
}

func TestAMandatoryAdRequiresMembershipThroughTheResolver(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.withAds(t, time.Hour, ad(1, adChat, 1, true, inWindow()))

	r.say(user, "abc")
	if len(r.tg.files()) != 0 || r.firstAd(t) != adURL {
		t.Fatalf("a user outside the ad's chat is held back with its button: %+v", r.tg.last())
	}
	r.tg.members[adChat] = map[int64]string{user: "member"}
	r.tg.reset()
	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("a member of the ad's chat passes: %+v", r.tg.last())
	}
}

func TestAnUnknownAnswerForAMandatoryAdNeverLetsAUserIn(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.withAds(t, time.Hour, ad(1, adChat, 1, true, inWindow()))
	r.tg.blind[adChat] = true

	r.say(user, "abc")
	if len(r.tg.files()) != 0 {
		t.Fatalf("nobody could tell, nobody gets in: %v", r.tg.files())
	}
	if len(r.adURLs()) != 0 {
		t.Fatalf("an honest «later» is not a join wall: %v", r.adURLs())
	}
}

func TestAnOptionalAdNeverBlocksWhateverTheAnswer(t *testing.T) {
	for name, blind := range map[string]bool{"a known outsider": false, "an unknown answer": true} {
		t.Run(name, func(t *testing.T) {
			r := setup(t)
			r.build(t, "abc")
			r.withAds(t, time.Hour, ad(1, adChat, 1, false, inWindow()))
			r.tg.blind[adChat] = blind
			r.say(user, "abc")
			if len(r.tg.files()) != 1 || r.firstAd(t) != adURL {
				t.Fatalf("delivered %v, buttons %v", r.tg.files(), r.adURLs())
			}
		})
	}
}

func TestAnOptionalAdIsNotOfferedToSomeoneAlreadyInItsChat(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.withAds(t, time.Hour, ad(1, adChat, 1, false, inWindow()))
	r.tg.members[adChat] = map[int64]string{user: "member"}
	r.say(user, "abc")
	if len(r.tg.files()) != 1 || len(r.adURLs()) != 0 {
		t.Fatalf("delivered %v, buttons %v", r.tg.files(), r.adURLs())
	}
}

func TestAdsRespectThePriorityOrderAndTheOwnersCap(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.withAds(t, time.Hour,
		ad(1, 0, 1, false, inWindow()), ad(2, 0, 9, false, inWindow()), ad(3, 0, 5, false, inWindow()))
	if err := r.st.SetSetting(t.Context(), promoplan.SettingMax, "2"); err != nil {
		t.Fatal(err)
	}
	r.say(user, "abc")
	titles := adTitles(r)
	if strings.Join(titles, ",") != "Ad2,Ad3" {
		t.Fatalf("the two best by priority, best first: %v", titles)
	}
	if err := r.st.SetSetting(t.Context(), promoplan.SettingMax, "0"); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.say(user, "abc")
	if len(adTitles(r)) != 0 {
		t.Fatalf("a cap of zero switches ads off: %v", adTitles(r))
	}
}

func adTitles(r *rig) []string {
	var out []string
	for _, s := range r.tg.out {
		if s.kb == nil {
			continue
		}
		for _, row := range s.kb.InlineKeyboard {
			for _, b := range row {
				if strings.HasPrefix(b.Text, "Ad") {
					out = append(out, b.Text)
				}
			}
		}
	}
	return out
}

func TestAdsComeAfterTheBotsOwnLocksOnTheJoinWall(t *testing.T) {
	r, _ := setupLocks(t)
	r.build(t, "abc")
	r.say(owner, "/gl add -200")                        // the renter's own mandatory lock
	r.say(owner, "/gl link https://example.com/s Site") // and an optional link
	r.tg.reset()
	plans := promoplantest.New(promoplan.Stored{Provider: strings.Repeat("a", 26), ValidUntil: time.Now().Add(time.Hour), Buttons: []linkv1.PlanButton{ad(1, adChat, 9, true, nil)}})
	p := promoplan.New(promoplan.Config{Plans: plans})
	if err := p.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	b, err := bot.New(r.tg, r.st, r.sp, r.mem, bot.Config{BotID: botID, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot", Ads: p},
		time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	r.say(user, "abc")
	want := []string{"https://t.me/mygroup", adURL, "https://example.com/s"}
	if got := r.adURLs(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("own lock, then the ad, then the optional link: %v", got)
	}
}

func TestAnExpiredPlanShowsNoButtons(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.withAds(t, -time.Minute, ad(1, adChat, 1, true, inWindow()), ad(2, 0, 1, false, inWindow()))
	r.say(user, "abc")
	if len(r.tg.files()) != 1 || len(r.adURLs()) != 0 {
		t.Fatalf("an expired plan neither blocks nor shows: delivered %v, buttons %v", r.tg.files(), r.adURLs())
	}
}

func TestWithoutAPromoBotTheBotIsUnchanged(t *testing.T) {
	r := setup(t)
	r.build(t, "abc")
	r.say(user, "abc")
	if len(r.tg.files()) != 1 || len(r.adURLs()) != 0 {
		t.Fatalf("delivered %v, buttons %v", r.tg.files(), r.adURLs())
	}
}

func TestAGuardianTicketThatSkipsTheOwnLocksSkipsTheAdsToo(t *testing.T) {
	r := guardRig(t)
	r.build(t, "abc")
	r.connect(t, store.GuardianBoth, false) // the guardian checks for its tickets
	r.withAds(t, time.Hour, ad(1, adChat, 1, true, inWindow()), ad(2, 0, 1, false, inWindow()))

	r.start(user, r.ticket(t, user, upName, "abc", 10*time.Minute))
	if len(r.tg.files()) != 1 || len(r.adURLs()) != 0 {
		t.Fatalf("a ticket that skips locks skips ads: delivered %v, buttons %v", r.tg.files(), r.adURLs())
	}

	r.tg.reset()
	r.start(user, "abc") // a direct start meets them
	if len(r.tg.files()) != 0 || r.firstAd(t) != adURL {
		t.Fatalf("a direct start meets the ad: %+v", r.tg.last())
	}
}
