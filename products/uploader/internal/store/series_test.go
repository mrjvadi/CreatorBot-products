package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mrjvadi/products/uploader/internal/code"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
	"github.com/mrjvadi/products/uploader/internal/store/storetest"
)

// aSeries makes «show / season 1» with two episodes and marks «show» as a
// series whose whole price is 500 and episode price 100 (toman).
func aSeries(t *testing.T, s *store.Store) (store.Series, string) {
	t.Helper()
	ctx := context.Background()
	show, err := s.CreateFolder(ctx, "Show", "")
	if err != nil {
		t.Fatal(err)
	}
	season, err := s.CreateFolder(ctx, "Season 1", show.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, slug string }{{"e1", "ep1"}, {"e2", "ep2"}} {
		codeWith(t, s, c.id, c.slug, 1)
	}
	if _, err := s.MoveCodes(ctx, []code.ID{"e1", "e2"}, season.ID); err != nil {
		t.Fatal(err)
	}
	v, err := s.CreateSeries(ctx, store.Series{FolderID: show.ID, Title: "Show", Currency: pay.IRT, PriceSeries: 500, PriceEpisode: 100, Visible: true})
	if err != nil {
		t.Fatal(err)
	}
	return v, season.ID
}

func fund(t *testing.T, s *store.Store, user, n int64) {
	t.Helper()
	if _, _, err := s.AdjustWallet(context.Background(), user, pay.IRT, n, 99, "fund"); err != nil {
		t.Fatal(err)
	}
}

func TestBuyingTheWholeSeriesCoversFutureEpisodes(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	v, season := aSeries(t, s)
	fund(t, s, 7, 600)
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindSeries, SeriesID: v.ID}, at); err != nil {
		t.Fatal(err)
	}
	if got := balance(t, s, 7); got != 100 {
		t.Fatalf("balance = %d, want 100", got)
	}
	// An episode added AFTER the purchase is covered too.
	codeWith(t, s, "e3", "ep3", 1)
	if _, err := s.MoveCodes(ctx, []code.ID{"e3"}, season); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"e1", "e2", "e3"} {
		a, err := s.SeriesAccessFor(ctx, 7, id)
		if err != nil || a.SeriesID != v.ID || !a.Paid || !a.Owned {
			t.Fatalf("%s: %+v %v", id, a, err)
		}
	}
	if a, _ := s.SeriesAccessFor(ctx, 8, "e3"); a.SeriesID != v.ID || !a.Paid || a.Owned {
		t.Fatalf("a stranger owns nothing: %+v", a)
	}
	// Buying it again is a conflict and costs nothing.
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindSeries, SeriesID: v.ID}, at); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("second purchase: %v", err)
	}
	if got := balance(t, s, 7); got != 100 {
		t.Fatalf("balance after the refused repeat = %d", got)
	}
	sumsMatch(t, s, 7)
}

func TestBuyingOneEpisodeGrantsOnlyThatOne(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	v, _ := aSeries(t, s)
	fund(t, s, 7, 150)
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindEpisode, SeriesID: v.ID, CodeID: "e1"}, at); err != nil {
		t.Fatal(err)
	}
	a1, _ := s.SeriesAccessFor(ctx, 7, "e1")
	a2, _ := s.SeriesAccessFor(ctx, 7, "e2")
	if !a1.Owned || a2.Owned {
		t.Fatalf("e1 %+v e2 %+v", a1, a2)
	}
	// 50 left: a second episode is out of reach, and an episode outside the
	// series cannot be bought as one.
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindEpisode, SeriesID: v.ID, CodeID: "e2"}, at); !errors.Is(err, store.ErrInsufficientFunds) {
		t.Fatalf("short: %v", err)
	}
	codeWith(t, s, "x1", "stray", 1)
	fund(t, s, 7, 500)
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindEpisode, SeriesID: v.ID, CodeID: "x1"}, at); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("a code outside the series: %v", err)
	}
	g, _ := s.UserSeriesGrant(ctx, 7, v.ID)
	if g.Whole || !g.Owns("e1") || g.Owns("e2") {
		t.Fatalf("grant: %+v", g)
	}
	sumsMatch(t, s, 7)
}

func TestAFreeSeriesAndACodeOutsideAnySeriesAreNotGated(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	v, _ := aSeries(t, s)
	codeWith(t, s, "x1", "stray", 1)
	if a, _ := s.SeriesAccessFor(ctx, 7, "x1"); a.SeriesID != 0 || a.Paid {
		t.Fatalf("outside: %+v", a)
	}
	v.PriceSeries, v.PriceEpisode = 0, 0
	if _, err := s.UpdateSeries(ctx, v); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.SeriesAccessFor(ctx, 7, "e1"); a.SeriesID != v.ID || a.Paid {
		t.Fatalf("free: %+v", a)
	}
}

func TestANewEpisodeIsAnnouncedOnceToWholeSeriesBuyersOnly(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	v, season := aSeries(t, s)
	fund(t, s, 7, 600)
	fund(t, s, 8, 600)
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindSeries, SeriesID: v.ID}, at); err != nil {
		t.Fatal(err)
	}
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 8, Kind: pay.KindEpisode, SeriesID: v.ID, CodeID: "e1"}, at); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SweepSeries(ctx); err != nil || n != 0 {
		t.Fatalf("the episodes that existed when the series was made are not new: %d %v", n, err)
	}
	codeWith(t, s, "e3", "ep3", 1)
	_, _ = s.MoveCodes(ctx, []code.ID{"e3"}, season)
	for i := 0; i < 3; i++ { // sweeping again must not queue again
		n, err := s.SweepSeries(ctx)
		want := 0
		if i == 0 {
			want = 1 // user 7 only; user 8 bought one episode, not the series
		}
		if err != nil || n != want {
			t.Fatalf("sweep %d queued %d, want %d (%v)", i, n, want, err)
		}
	}
	got, err := s.ClaimSeriesNotices(ctx, 10, at)
	if err != nil || len(got) != 1 || got[0].User != 7 || got[0].Slug != "ep3" || got[0].SeriesTitle != "Show" {
		t.Fatalf("claimed %+v %v", got, err)
	}
	if again, _ := s.ClaimSeriesNotices(ctx, 10, at); len(again) != 0 {
		t.Fatalf("a notice is claimed once: %+v", again)
	}
}

func TestRefundingASeriesPaymentTakesItBack(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	v, _ := aSeries(t, s)
	p, err := storetest.CreateSubjectPayment(ctx, s, 7, pay.Subject{Kind: pay.KindSeries, SeriesID: v.ID, Currency: pay.IRT, Amount: 500}, pay.Card, "")
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != pay.KindSeries || p.SeriesID != v.ID || p.Subject != "Show" {
		t.Fatalf("payment: %+v", p)
	}
	_, _, _ = storetest.ConfirmPayment(ctx, s, p.ID, 99, "", at)
	if a, _ := s.SeriesAccessFor(ctx, 7, "e1"); !a.Owned {
		t.Fatal("a confirmed series payment grants it")
	}
	if _, _, err := s.RefundPaymentToWallet(ctx, p.ID, 99, at); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.SeriesAccessFor(ctx, 7, "e1"); a.Owned {
		t.Fatal("a refunded series is still held")
	}
	if got := balance(t, s, 7); got != 500 {
		t.Fatalf("refund to wallet = %d", got)
	}
	st, err := s.SeriesStatsFor(ctx, v.ID)
	if err != nil || st.Episodes != 2 {
		t.Fatalf("%+v %v", st, err)
	}
}

func TestSeriesSeenReturnsTheLastVisit(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	v, _ := aSeries(t, s)
	first := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)
	if prev, err := s.TouchSeriesSeen(ctx, 7, v.ID, first); err != nil || !prev.IsZero() {
		t.Fatalf("first visit: %v %v", prev, err)
	}
	if prev, err := s.TouchSeriesSeen(ctx, 7, v.ID, first.Add(time.Hour)); err != nil || !prev.Equal(first) {
		t.Fatalf("second visit: %v %v", prev, err)
	}
}

func TestASeriesWithBuyersCannotBeDeleted(t *testing.T) {
	s := payStore(t, "inst_A")
	ctx := context.Background()
	v, _ := aSeries(t, s)
	fund(t, s, 7, 600)
	if _, err := s.PayWithWallet(ctx, store.WalletPurchase{User: 7, Kind: pay.KindSeries, SeriesID: v.ID}, at); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteSeries(ctx, v.ID); !errors.Is(err, store.ErrSeriesSold) {
		t.Fatalf("delete: %v", err)
	}
}
