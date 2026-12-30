package linkapi_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/texts"
	"github.com/mrjvadi/products/promo/internal/worldtest"
)

func saw(ad int32, user int64) promoplan.Seen {
	return promoplan.Seen{Button: int64(ad), User: user, At: time.Now().UnixMilli()}
}

func viewers(t *testing.T, w *worldtest.World, subject string) int {
	t.Helper()
	var n int
	if err := w.Store.Pool().QueryRow(context.Background(), "select count(*) from report_viewers v join report_runs r on r.id = v.run_id where r.subject = $1",
		subject).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestABotReportsOnlyTheButtonsItShowsAndEachPersonCountsOnce(t *testing.T) {
	ctx := context.Background()
	w := worldtest.New(t)
	mine, other := w.AddBot("bot1", "guardian"), w.AddBot("bot2", "guardian")
	aimed := start(t, w, func(s *ads.Spec) { s.Target = ads.Target{Kind: ads.TargetBots, Bots: []string{mine.Self.Address}} })
	for range 2 { // a batch sent again changes nothing
		if err := mine.Saw(ctx, w.Self, saw(aimed.ID, 5), saw(aimed.ID, 5), saw(aimed.ID, 6), saw(999, 7)); err != nil {
			t.Fatal(err)
		}
	}
	if err := other.Saw(ctx, w.Self, saw(aimed.ID, 8)); err != nil {
		t.Fatal(err)
	}
	if n := viewers(t, w, "ad:1"); n != 2 {
		t.Fatalf("viewers = %d, want the two this ad's own bot showed it to", n)
	}
	if err := w.Stranger().Saw(ctx, w.Self, saw(aimed.ID, 9)); err == nil {
		t.Fatal("a stranger was heard")
	}
}

func TestWithPeopleOffNothingIsRecordedAndTheBotIsTold(t *testing.T) {
	ctx := context.Background()
	w := worldtest.New(t)
	bot := w.AddBot("bot1", "guardian")
	a := start(t, w, nil)
	if err := w.Switches.Change(ctx, texts.FeatureAdPeople, features.ValueOff); err != nil {
		t.Fatal(err)
	}
	var refused link.ErrRefused
	if err := bot.Saw(ctx, w.Self, saw(a.ID, 5)); !errors.As(err, &refused) || refused.Code != "feature_off" {
		t.Fatal(err)
	}
	if n := viewers(t, w, "ad:1"); n != 0 {
		t.Fatal(n)
	}
}
