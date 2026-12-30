package bot

import (
	"context"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/switches"
)

type adList []linkv1.PlanButton

func (a adList) Active(context.Context, time.Time, int) []linkv1.PlanButton { return a }

type sightings []linkv1.PlanButton

func (s *sightings) Saw(_ int64, b []linkv1.PlanButton) { *s = append(*s, b...) }

type settingRows struct {
	Store
	rows map[string]string
}

func (s settingRows) Setting(context.Context, string) (string, error) { return "", nil }

func (s settingRows) SettingsByKeys(context.Context, []string) (map[string]string, error) {
	return s.rows, nil
}

func TestOnlyADeliveredAdIsReportedAndOnlyWhileSwitchedOn(t *testing.T) {
	ctx := context.Background()
	var got sightings
	st := settingRows{rows: map[string]string{}}
	b := &Bot{sightings: &got, store: st, now: time.Now,
		ads: adList{{URL: "https://t.me/shown"}, {URL: "https://t.me/other"}}}
	kb := &tg.InlineKeyboardMarkup{InlineKeyboard: [][]tg.InlineKeyboardButton{{{URL: "https://t.me/shown"}}}}

	b.saw(ctx, 7, 0, kb) // nothing was delivered
	b.saw(ctx, 7, 1, kb)
	st.rows["feature."+switches.AdSightings] = "0"
	b.saw(ctx, 7, 2, kb)
	if len(got) != 1 || got[0].URL != "https://t.me/shown" {
		t.Fatalf("reported %+v", got)
	}
}
