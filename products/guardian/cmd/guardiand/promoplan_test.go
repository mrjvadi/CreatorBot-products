package main

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/natsx"

	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/guardian/internal/testdb"
	"github.com/mrjvadi/products/guardian/internal/texts"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/link"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/memberlink/memberlinktest"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/run"
)

// pairedPromo is a promo bot on the bus, paired with self; it counts how often
// it is asked for its plan. It returns the guardian's side of the pairing.
func pairedPromo(t *testing.T, url string, self link.Self) (link.Store, *atomic.Int32) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	promo := link.Self{Address: link.AddressOf("promo-instance"), Product: promoplan.ProductPromo, Username: func() string { return "promo_bot" }}
	ours, theirs := memberlinktest.NewMemStore(), memberlinktest.NewMemStore()
	_, in, err := theirs.Create(ctx, link.NewPair{Address: self.Address, Product: "guardian", Username: "g_bot"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ours.Put(ctx, link.NewPair{Address: promo.Address, Product: promoplan.ProductPromo, Username: "promo_bot"}, in); err != nil {
		t.Fatal(err)
	}
	if _, err := theirs.Confirm(ctx, self.Address); err != nil {
		t.Fatal(err)
	}
	asked := &atomic.Int32{}
	conn := memberlinktest.Connect(t, url)
	srv := link.NewServer(conn, promo, theirs, memberlinktest.Quiet())
	srv.Handle(linkv1.OpPromoPlan, func(context.Context, link.Pair, []byte) (any, error) {
		asked.Add(1)
		return linkv1.Plan{Rev: 1}, nil
	})
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := srv.Start(ctx); err != nil {
			t.Error(err)
		}
	}()
	t.Cleanup(func() { cancel(); <-done })
	for deadline := time.Now().Add(5 * time.Second); conn.NumSubscriptions() == 0 && time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
	}
	_ = conn.Flush()
	return ours, asked
}

func TestSwitchingAdsOffStopsPullingAdPlans(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, testdb.New(t).AppDSN, "inst_A")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	log := slog.New(slog.DiscardHandler)
	switches, err := features.New(texts.Features(), st, log)
	if err != nil {
		t.Fatal(err)
	}
	url := memberlinktest.NATS(t)
	self := link.Self{Address: link.AddressOf("inst_A"), Product: "guardian", Username: func() string { return "g_bot" }}
	links, asked := pairedPromo(t, url, self)
	bus, err := natsx.Connect(url, "guardian-test", log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(bus.Close)

	// runFor wires the ads as start does and lets them pull for a while.
	runFor := func() {
		pw := wirePromo(&run.Process{Log: log}, parts{st: st}, &memberlink.Wiring{Links: links, Self: self}, bus,
			func(ctx context.Context) bool { return switches.On(ctx, texts.FeatureAds) },
			func(ctx context.Context) bool { return switches.On(ctx, texts.FeatureAdSightings) })
		runCtx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		pw.Run(runCtx)
	}
	if err := switches.Change(ctx, texts.FeatureAds, features.ValueOff); err != nil {
		t.Fatal(err)
	}
	runFor()
	if n := asked.Load(); n != 0 {
		t.Fatalf("switched off, the promo bot was asked %d times", n)
	}
	if err := switches.Change(ctx, texts.FeatureAds, features.ValueOn); err != nil {
		t.Fatal(err)
	}
	runFor()
	if asked.Load() == 0 {
		t.Fatal("switched on, the promo bot was not asked")
	}
}
