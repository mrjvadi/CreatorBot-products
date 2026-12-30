package linkapi_test

import (
	"context"
	"testing"

	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/promo/internal/texts"
	"github.com/mrjvadi/products/promo/internal/worldtest"
)

func TestConnectedBotsGetNoButtonsWhileAPartIsOffAndGetThemBackAfter(t *testing.T) {
	ctx := context.Background()
	w := worldtest.New(t)
	bot := w.AddBot("bot1", "uploader")
	start(t, w, nil)
	for _, key := range []string{texts.FeatureBot, texts.FeatureConnected, texts.FeatureJoinButtons} {
		if err := w.Switches.Change(ctx, key, features.ValueOff); err != nil {
			t.Fatal(err)
		}
		if p, err := bot.Plan(ctx, w.Self, 0); err != nil || len(p.Buttons) != 0 {
			t.Fatal(key, p.Buttons, err)
		}
		if err := w.Switches.Change(ctx, key, features.ValueOn); err != nil {
			t.Fatal(err)
		}
		if p, err := bot.Plan(ctx, w.Self, 0); err != nil || len(p.Buttons) != 1 {
			t.Fatal(key, p.Buttons, err)
		}
	}
}
