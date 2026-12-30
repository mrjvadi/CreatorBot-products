package bot_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/botkit"
	"github.com/mrjvadi/platform-sdk-go/redisx"

	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/texts"
)

func redisStore(t *testing.T, ns string) botkit.Store {
	t.Helper()
	url := os.Getenv("REDIS_TEST_URL")
	if url == "" {
		t.Skip("REDIS_TEST_URL is not set: the draft store needs a real Redis")
	}
	rdb, err := redisx.Open(context.Background(), url, "promo-test:"+ns+":")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return botkit.NewRedisStore(rdb)
}

// G-21: state that must outlive a process lives in Redis. A second Bot on the
// same Redis stands for the process after a restart.
func TestAHalfMadeAdSurvivesARestartOfTheBot(t *testing.T) {
	store := redisStore(t, strings.ReplaceAll(t.Name(), "/", "_"))
	before := setupWith(t, "", store)
	before.tap(owner, "n")
	before.tap(owner, "wc:-100")
	before.tap(owner, "wm:1")
	before.tap(owner, "wa")
	before.tap(owner, "ww:"+texts.WhenNight)

	after := setupWith(t, "", store) // a new process: nothing in its memory
	if s := after.tap(owner, "wy"); hasButton(s, fa.T(texts.BtnPause)) == nil {
		t.Fatal("the confirmation after a restart did not create the ad:", s)
	}
	list, _ := after.st.Ads(context.Background())
	if len(list) != 1 || !list[0].Mandatory || list[0].ChatID != -100 || list[0].State != ads.Active {
		t.Fatal(list)
	}
	// the draft is gone once used, in the store too
	if after.tap(owner, "wy"); after.tg.lastToast() != texts.WizardExpired(fa) {
		t.Fatal(after.tg.lastToast())
	}
}

func TestACancelledWizardIsGoneForTheNextProcessToo(t *testing.T) {
	store := redisStore(t, strings.ReplaceAll(t.Name(), "/", "_"))
	before := setupWith(t, "", store)
	before.tap(owner, "n")
	before.tap(owner, "wc:-100")
	before.tap(owner, "h") // home: cancels
	after := setupWith(t, "", store)
	if after.tap(owner, "wm:1"); after.tg.lastToast() != texts.WizardExpired(fa) {
		t.Fatal("a cancelled draft came back:", after.tg.lastToast())
	}
}

func TestAnUnfinishedAdIsKeptThirtyMinutesFromTheLastTap(t *testing.T) {
	now := t0
	store := botkit.NewMemStore(func() time.Time { return now })
	r := setupWith(t, "", store)
	r.tap(owner, "n")
	r.tap(owner, "wc:-100")
	now = now.Add(29 * time.Minute)
	r.tap(owner, "wm:1") // a tap renews the time
	now = now.Add(29 * time.Minute)
	if r.tap(owner, "wa"); r.tg.lastToast() == texts.WizardExpired(fa) {
		t.Fatal("the draft expired although the last tap was 29 minutes ago")
	}
	now = now.Add(31 * time.Minute)
	if r.tap(owner, "ww:"+texts.WhenAlways); r.tg.lastToast() != texts.WizardExpired(fa) {
		t.Fatal("the draft outlived its 30 minutes")
	}
}
