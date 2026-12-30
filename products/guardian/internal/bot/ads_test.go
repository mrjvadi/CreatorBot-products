package bot_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/promoplan/promoplantest"
)

const (
	allDays = 0x7f
	adChat  = int64(-500)
	adURL   = "https://t.me/ad1?start=p1b1" // carries the attribution
	adOther = "https://t.me/ad2?start=p2b1"
)

// The rig's clock is 15:30 in Tehran (minute 930).
func inWindow() []linkv1.Window  { return []linkv1.Window{{Days: allDays, From: 900, To: 1000}} }
func outWindow() []linkv1.Window { return []linkv1.Window{{Days: allDays, From: 0, To: 600}} }

func ad(id, chat int64, prio int, mandatory bool, w []linkv1.Window) linkv1.PlanButton {
	url := fmt.Sprintf("https://t.me/ad%d?start=p%db1", id, id)
	return linkv1.PlanButton{ID: id, ChatID: chat, Title: "Ad" + string(rune('0'+id)), URL: url, Style: linkv1.StyleSuccess,
		Mandatory: mandatory, Priority: prio, Windows: w}
}

// seenLog is a Sighter that keeps what it was told.
type seenLog struct{ told []string }

func (s *seenLog) Saw(user int64, buttons []linkv1.PlanButton) {
	for _, b := range buttons {
		s.told = append(s.told, fmt.Sprintf("%d:%d", user, b.ID))
	}
}

// withAds rebuilds the bot with a Puller holding one plan of buttons.
func (r *rig) withAds(validFor time.Duration, buttons ...linkv1.PlanButton) {
	r.t.Helper()
	plans := promoplantest.New(promoplan.Stored{Provider: strings.Repeat("a", 26), Rev: 1, ValidUntil: r.now.Add(validFor), PulledAt: r.now, Buttons: buttons})
	p := promoplan.New(promoplan.Config{Plans: plans, Now: func() time.Time { return r.now }})
	if err := p.Load(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
	b, err := bot.New(r.tg, r.st, bot.Config{Username: "my_guard_bot", Box: r.box, Limiter: &bot.MemoryLimiter{}, Words: r.words, Ads: p, Sightings: &r.seen},
		func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		r.t.Fatal(err)
	}
	r.bot = b
}

// urls is every URL button of the last message, in order.
func (r *rig) urls() []string {
	var out []string
	if r.tg.count() == 0 {
		return nil
	}
	for _, row := range r.tg.last().kb.InlineKeyboard {
		for _, b := range row {
			if b.URL != "" {
				out = append(out, b.URL)
			}
		}
	}
	return out
}

// gotTicket is whether the last message carries the ticket link to the
// uploader (ticketOf would stop the test on a message that does not).
func (r *rig) gotTicket() bool {
	kb := r.tg.last().kb
	return kb != nil && len(kb.InlineKeyboard) > 0 && strings.HasPrefix(kb.InlineKeyboard[0][0].URL, "https://t.me/files_up_bot?start=")
}

func TestAnAdInsideItsWindowShowsItsButtonAndOutsideItDoesNot(t *testing.T) {
	for name, tc := range map[string]struct {
		w    []linkv1.Window
		want bool
	}{"inside": {inWindow(), true}, "outside": {outWindow(), false}} {
		t.Run(name, func(t *testing.T) {
			r := setup(t)
			r.withAds(time.Hour, ad(1, 0, 1, false, tc.w))
			r.start(alice, r.code.Code)
			if !r.gotTicket() {
				t.Fatalf("an ad never blocks the way on: %+v", r.tg.last())
			}
			shown := strings.Contains(strings.Join(r.urls(), ","), adURL)
			if shown != tc.want {
				t.Fatalf("shown = %v, want %v (%v)", shown, tc.want, r.urls())
			}
		})
	}
}

func TestAnAdButtonKeepsItsStyleAndItsUrlExactly(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, 0, 1, false, inWindow()))
	r.start(alice, r.code.Code)
	for _, row := range r.tg.last().kb.InlineKeyboard {
		for _, b := range row {
			if b.URL == adURL && b.Style == linkv1.StyleSuccess && b.Text == "Ad1" {
				return
			}
		}
	}
	t.Fatalf("%+v", r.tg.last().kb)
}

func TestAMandatoryAdRequiresMembershipThroughTheResolver(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, adChat, 1, true, inWindow()))
	r.start(alice, r.code.Code)
	if r.gotTicket() || strings.Join(r.urls(), ",") != adURL || r.refusals(bot.ReasonJoin) != 1 {
		t.Fatalf("outside the ad's chat the user meets its button: %+v", r.tg.last())
	}
	r.tg.members[[2]int64{adChat, alice}] = "member"
	r.press(alice, "ck:"+r.code.Code)
	if !r.gotTicket() {
		t.Fatalf("a member of the ad's chat passes: %+v", r.tg.last())
	}
}

func TestAnUnknownAnswerForAMandatoryAdNeverLetsAUserIn(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, adChat, 1, true, inWindow()))
	r.tg.failing[adChat] = true
	r.start(alice, r.code.Code)
	if r.gotTicket() || len(r.urls()) != 0 || r.refusals(bot.ReasonUnverifiable) != 1 {
		t.Fatalf("nobody could tell, nobody gets in, and no join wall is shown: %+v", r.tg.last())
	}
}

func TestAnOptionalAdNeverBlocksWhateverTheAnswer(t *testing.T) {
	for name, failing := range map[string]bool{"a known outsider": false, "an unknown answer": true} {
		t.Run(name, func(t *testing.T) {
			r := setup(t)
			r.withAds(time.Hour, ad(1, adChat, 1, false, inWindow()))
			r.tg.failing[adChat] = failing
			r.start(alice, r.code.Code)
			if !r.gotTicket() || !strings.Contains(strings.Join(r.urls(), ","), adURL) {
				t.Fatalf("%+v", r.tg.last())
			}
		})
	}
}

func TestAnOptionalAdIsNotOfferedToSomeoneAlreadyInItsChat(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, adChat, 1, false, inWindow()))
	r.tg.members[[2]int64{adChat, alice}] = "member"
	r.start(alice, r.code.Code)
	if !r.gotTicket() || strings.Contains(strings.Join(r.urls(), ","), adURL) {
		t.Fatalf("%+v", r.tg.last())
	}
}

func TestAdsRespectThePriorityOrderAndTheOwnersCap(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, 0, 1, false, inWindow()), ad(2, 0, 9, false, inWindow()), ad(3, 0, 5, false, inWindow()))
	r.setting(texts.KeyAdMax, "2")
	r.start(alice, r.code.Code)
	got := r.urls() // the ticket link first, then the two best ads
	if len(got) != 3 || got[1] != adOther || got[2] != "https://t.me/ad3?start=p3b1" {
		t.Fatalf("the two best by priority, best first: %v", got)
	}
	r.setting(texts.KeyAdMax, "0")
	r.start(alice, r.code.Code)
	if len(r.urls()) != 1 {
		t.Fatalf("a cap of zero switches ads off: %v", r.urls())
	}
}

func TestAdsComeAfterTheOwnersLocksOnTheJoinWall(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Main", "https://t.me/mainchan")
	r.withAds(time.Hour, ad(1, adChat, 9, true, inWindow()), ad(2, 0, 1, false, inWindow()))
	r.start(alice, r.code.Code)
	want := "https://t.me/mainchan," + adURL + "," + adOther
	if got := strings.Join(r.urls(), ","); got != want {
		t.Fatalf("own lock, then the required ad, then the offered one: %v", got)
	}
}

func TestAnExpiredPlanShowsNoButtons(t *testing.T) {
	r := setup(t)
	r.withAds(-time.Minute, ad(1, adChat, 1, true, inWindow()), ad(2, 0, 1, false, inWindow()))
	r.start(alice, r.code.Code)
	if !r.gotTicket() || len(r.urls()) != 1 {
		t.Fatalf("an expired plan neither blocks nor shows: %+v", r.tg.last())
	}
}

func TestWithoutAPromoBotTheBotIsUnchanged(t *testing.T) {
	r := setup(t)
	r.start(alice, r.code.Code)
	if !r.gotTicket() || len(r.urls()) != 1 {
		t.Fatalf("%+v", r.tg.last())
	}
}

func TestMembershipCheckedInTheUploaderSkipsTheAdsLikeTheLocks(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, adChat, 1, true, inWindow()), ad(2, 0, 1, false, inWindow()))
	if err := r.st.SetTargetMembership(context.Background(), r.up.ID, store.MembershipUploader); err != nil {
		t.Fatal(err)
	}
	r.tg.failing[adChat] = true // would be "cannot check" if the guardian asked
	r.start(alice, r.code.Code)
	if !r.gotTicket() || len(r.urls()) != 1 {
		t.Fatalf("the uploader checks and shows its own: %+v", r.tg.last())
	}
}

// The texts table is pure and cannot import the kit, so it repeats the cap's
// default and range; this keeps the two from drifting.
func TestTheAdCapSettingMatchesTheKitsDefaultAndRange(t *testing.T) {
	it, ok := texts.Find(texts.KeyAdMax)
	if !ok || it.Default != strconv.Itoa(promoplan.DefaultMax) || it.Max != promoplan.MaxCap || it.Min != 0 {
		t.Fatalf("%+v", it)
	}
}
