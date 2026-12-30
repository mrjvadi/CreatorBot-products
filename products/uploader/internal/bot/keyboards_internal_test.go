package bot

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/botcopy"
	"github.com/mrjvadi/products/uploader/internal/pay"
	"github.com/mrjvadi/products/uploader/internal/store"
)

type noSettings struct{}

func (noSettings) Setting(context.Context, string) (string, error) { return "", nil }

type kbTG struct {
	Telegram
	kb *tg.InlineKeyboardMarkup
}

func (k *kbTG) SendMessage(_ context.Context, _ int64, _ string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	k.kb = kb
	return tg.Message{MessageID: 1}, nil
}

// asDeclared checks a real keyboard against the screen the panel's demo draws:
// the same fixed buttons in the same order, and anything else only where the
// screen says the bot lists rows of its own.
func asDeclared(t *testing.T, screen string, kb *tg.InlineKeyboardMarkup) {
	t.Helper()
	var fixed []string
	listed := false
	for _, s := range botcopy.Registry().Screens {
		if s.ID != screen {
			continue
		}
		for _, row := range s.Rows {
			for _, b := range row {
				if b.Data {
					listed = true
				} else {
					fixed = append(fixed, b.Default)
				}
			}
		}
	}
	var got []string
	for _, row := range kb.InlineKeyboard {
		for _, b := range row {
			i := slices.IndexFunc(fixed, func(label string) bool { return strings.HasPrefix(b.Text, label) })
			switch {
			case i >= 0:
				got = append(got, fixed[i])
			case !listed:
				t.Errorf("%s: %q is not declared", screen, b.Text)
			}
		}
	}
	if !slices.Equal(got, fixed) {
		t.Errorf("%s: buttons %q, declared %q", screen, got, fixed)
	}
}

func TestKeyboardsAreTheDeclaredOnes(t *testing.T) {
	ctx := context.Background()
	sent := &kbTG{}
	b := &Bot{words: botcopy.Must(noSettings{}, botcopy.Options{}), tg: sent, now: time.Now}
	plans := []pay.Plan{{ID: 1, Title: "یک‌ماهه", PriceMinor: 120000, Currency: pay.IRT, DurationDays: 30}}
	asDeclared(t, "plans", b.planKeyboard(ctx, plans, "u:m"))
	asDeclared(t, "entitlement", b.planKeyboard(ctx, plans, "u:x"))
	asDeclared(t, "verified", b.paidKeyboard(ctx, "film-1"))
	asDeclared(t, "saved", b.foRootKeyboard(ctx))

	series := store.Series{ID: 3, Title: "آموزش", PriceSeries: 100, Currency: pay.IRT}
	episodes := []store.Episode{{CodeID: "a"}, {CodeID: "b"}}
	grant := store.SeriesGrant{Episodes: map[string]bool{"a": true}}
	asDeclared(t, "series", b.seriesKeyboard(ctx, series, grant, episodes, time.Time{}))

	for screen, method := range map[string]pay.Method{"card": pay.Card, "ton": pay.TONWal} {
		showPayRef(ctx, b, 7, 0, map[string]string{"m": string(method), "amt": "10", "card": "6037", "ton": "UQ", "pay": "1"}, "")
		asDeclared(t, screen, sent.kb)
	}
	b.payProofDone(ctx, 7, 0, false)
	asDeclared(t, "closed", sent.kb)
}
