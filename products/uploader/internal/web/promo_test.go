package web

import (
	"context"
	"net/http"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
)

type theAds []linkv1.PlanButton

func (a theAds) Active(_ context.Context, _ time.Time, max int) []linkv1.PlanButton {
	return a[:min(max, len(a))]
}

func promoHarness(t *testing.T, src any) *harness {
	t.Helper()
	h := newHarness(t)
	ext := map[string]any{}
	if src != nil {
		ext[ExtPromo] = src
	}
	h2, err := New(Options{Store: h.st, Sponsor: h.sp, Key: h.h.key, Instance: instance, Now: h.h.now, Messenger: h.tg, Ext: ext})
	if err != nil {
		t.Fatal(err)
	}
	h.h = h2
	return h
}

func TestThePanelListsTheAdsThatAreOnNowWithinTheCap(t *testing.T) {
	h := promoHarness(t, theAds{{ID: 1, Title: "A"}, {ID: 2, Title: "B"}})
	var got promoView
	expect(t, h.do(100, "GET", "/api/promo/active", nil, &got), http.StatusOK)
	if !got.Enabled || got.Max != 5 || len(got.Active) != 2 {
		t.Fatalf("%+v", got)
	}
	expect(t, h.do(100, "PUT", "/api/promo/max", map[string]int{"max": 1}, &got), http.StatusOK)
	if got.Max != 1 || len(got.Active) != 1 {
		t.Fatalf("a new cap shows at once: %+v", got)
	}
}

func TestTheAdCapStaysInItsRangeAndNeedsSettingsRights(t *testing.T) {
	h := promoHarness(t, theAds{})
	expect(t, h.do(100, "PUT", "/api/promo/max", map[string]int{"max": 11}, nil), http.StatusBadRequest)
	expect(t, h.do(100, "PUT", "/api/promo/max", map[string]int{"max": -1}, nil), http.StatusBadRequest)
	expect(t, h.do(200, "PUT", "/api/promo/max", map[string]int{"max": 3}, nil), http.StatusForbidden)
	expect(t, h.do(200, "GET", "/api/promo/active", nil, nil), http.StatusOK) // codes admins may look
	expect(t, h.do(300, "GET", "/api/promo/active", nil, nil), http.StatusForbidden)
}

func TestWithoutABusThePanelSaysAdsAreOff(t *testing.T) {
	h := promoHarness(t, nil)
	var got promoView
	expect(t, h.do(100, "GET", "/api/promo/active", nil, &got), http.StatusOK)
	if got.Enabled || len(got.Active) != 0 {
		t.Fatalf("%+v", got)
	}
}
