package bot_test

import (
	"slices"
	"testing"
	"time"
)

func TestOnlyTheAdsActuallyShownAreReported(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, adChat, 2, true, inWindow()), ad(2, 0, 1, false, inWindow()), ad(3, 0, 1, false, outWindow()))
	r.start(alice, r.code.Code) // the join wall
	if !slices.Contains(r.seen.told, "100:1") || !slices.Contains(r.seen.told, "100:2") || slices.Contains(r.seen.told, "100:3") {
		t.Fatal(r.seen.told)
	}
}

func TestAMessageTelegramRefusesIsNotASighting(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, 0, 1, false, inWindow()))
	r.tg.refuseSends = true
	r.start(alice, r.code.Code)
	if len(r.seen.told) != 0 {
		t.Fatal("nobody saw it", r.seen.told)
	}
}

func TestWithSightingsOffTheAdIsShownAndNobodyIsReported(t *testing.T) {
	r := setup(t)
	r.withAds(time.Hour, ad(1, 0, 1, false, inWindow()))
	r.off("ad_sightings")
	r.start(alice, r.code.Code)
	if len(r.urls()) < 2 || len(r.seen.told) != 0 {
		t.Fatal(r.urls(), r.seen.told)
	}
}
