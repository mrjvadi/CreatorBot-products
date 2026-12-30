package bot_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/mrjvadi/products/promo/internal/bot"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/testdb"
	"github.com/mrjvadi/products/promo/internal/texts"
)

type switches map[string]bool // the ones switched off

func (s switches) On(_ context.Context, key string) bool { return !s[key] }

func TestAButtonOfAPartSwitchedOffSaysSoAndDoesNothing(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, testdb.New(t).AppDSN, "inst_B")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	_ = st.EnsureOwner(ctx, owner)
	off := switches{}
	tgw := &fakeTG{}
	b, err := bot.New(tgw, st, fakeMembers{}, fakeFleet{}, bot.Config{Username: "promo_bot", BusUp: func() bool { return true }, Features: off},
		func() time.Time { return t0 }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	for data, key := range map[string]string{"s": texts.FeatureStats, "n": texts.FeatureJoinButtons, "r:1": texts.FeatureJoinButtons,
		"Bm": texts.FeatureBanners, "rl": texts.FeatureReportView} {
		clear(off)
		off[key] = true
		before := tgw.count()
		b.Handle(ctx, press(owner, data))
		if tgw.count() != before && data != "rl" {
			t.Error(data, "showed a screen", tgw.last().text)
		}
		if data != "rl" && tgw.lastToast() != fa.T(texts.FeatureOff) {
			t.Error(data, tgw.lastToast())
		}
	}
	clear(off)
	off[texts.FeatureBot] = true
	b.Handle(ctx, msg(stranger, "/start"))
	if got := tgw.last(); got.text == strangerLine || got.kb != nil {
		t.Error("a paused bot must say it is paused", got.text)
	}
}
