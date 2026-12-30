package bot_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/features"
)

func TestWithTheLockOffTheWayOnIsGivenWithoutAJoinCheck(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Main", "https://t.me/mainchan")
	r.setting("feature.lock", "0")
	r.start(alice, r.code.Code)
	if !r.gotTicket() {
		t.Fatalf("%+v", r.tg.last())
	}
	r.press(alice, "ck:"+r.code.Code) // the old "I joined" button
	if !r.gotTicket() || r.refusals(bot.ReasonJoin) != 0 {
		t.Fatalf("%+v", r.tg.last())
	}
	r.setting("feature.lock", "1")
	r.start(alice, r.code.Code)
	if r.gotTicket() || r.refusals(bot.ReasonJoin) != 1 {
		t.Fatal("switching it on brings the same lock back")
	}
}

// flaky is the store's settings with a switch that makes reading them fail.
type flaky struct {
	*store.Store
	down bool
}

func (f *flaky) Settings(ctx context.Context) (map[string]string, error) {
	if f.down {
		return nil, errors.New("database is away")
	}
	return f.Store.Settings(ctx)
}

func TestAFailedSettingsReadNeverOpensTheLock(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Main", "https://t.me/mainchan")
	f := &flaky{Store: r.st}
	sw, err := features.New(texts.Features(), f, nil)
	if err != nil {
		t.Fatal(err)
	}
	b, err := bot.New(r.tg, r.st, bot.Config{Username: "my_guard_bot", Box: r.box, Limiter: &bot.MemoryLimiter{}, Words: r.words, Features: sw},
		func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	f.down = true // never read: the default, which is locked
	r.start(alice, r.code.Code)
	if r.gotTicket() {
		t.Fatal("a failed read opened the lock")
	}
	f.down = false
	if err := sw.Change(t.Context(), texts.FeatureLock, "1"); err != nil {
		t.Fatal(err)
	}
	f.down = true
	r.start(alice, r.code.Code)
	if r.gotTicket() {
		t.Fatal("the last known state was locked")
	}
}

func TestWithTheRobotCheckOffNobodyIsAskedAndAnOldButtonGoesOn(t *testing.T) {
	r := setup(t)
	r.setting(texts.KeyRobotOn, "1")
	r.start(alice, r.code.Code)
	if r.gotTicket() {
		t.Fatal("the check is on")
	}
	r.setting(texts.KeyRobotOn, "0")
	r.press(alice, "rb:"+r.code.Code)
	if !r.gotTicket() {
		t.Fatalf("%+v", r.tg.last())
	}
	if !strings.Contains(strings.Join(r.tg.toasts, "|"), "خاموش") {
		t.Fatal("no answer to the old button", r.tg.toasts)
	}
	if u, err := r.st.User(t.Context(), alice); err != nil || u.Verified {
		t.Fatal("an old button must not mark anyone verified", u, err)
	}
}

func TestWithAdsOffNotEvenAMandatoryAdIsShown(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, adChat, 1, true, inWindow()))
	sw, _ := features.New(texts.Features(), r.st, nil)
	if err := sw.Change(t.Context(), texts.FeatureAds, "0"); err != nil {
		t.Fatal(err)
	}
	r.start(alice, r.code.Code)
	if !r.gotTicket() || strings.Contains(strings.Join(r.urls(), ","), adURL) {
		t.Fatalf("%v", r.urls())
	}
	if err := sw.Change(t.Context(), texts.FeatureAds, "1"); err != nil {
		t.Fatal(err)
	}
	r.start(alice, r.code.Code)
	if r.gotTicket() {
		t.Fatal("the mandatory ad is back")
	}
}

func TestWithWarningsOffAnUnverifiableLockStaysShutAndSilent(t *testing.T) {
	r := setup(t)
	r.lock(-1001, "Chan", "https://t.me/chan")
	r.tg.failing[-1001] = true
	r.setting("feature.lock_warnings", "0")
	r.start(alice, r.code.Code)
	if r.gotTicket() {
		t.Fatal("still shut")
	}
	for _, m := range r.tg.out {
		if m.chat == owner {
			t.Fatal("an admin was warned", m.text)
		}
	}
}

func TestWithStatsOffNothingIsCounted(t *testing.T) {
	r := setup(t)
	r.setting("feature.stats", "0")
	r.start(alice, r.code.Code)
	if !r.gotTicket() {
		t.Fatal("the main job goes on")
	}
	got, _ := r.st.CodeByID(t.Context(), r.code.ID)
	if r.counter(store.KindEntered)+r.counter(store.KindSent) != 0 || got.Entered+got.Sent != 0 {
		t.Fatal("counted", got)
	}
}
