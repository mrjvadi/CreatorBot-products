package bot

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/viewad"
)

type viewTG struct {
	sent []string
	fail error
}

func (v *viewTG) SendFileOpts(_ context.Context, _ int64, _, id, _ string, _ tg.SendOpts) (tg.Message, error) {
	if v.fail != nil {
		return tg.Message{}, v.fail
	}
	v.sent = append(v.sent, id)
	return tg.Message{MessageID: int64(len(v.sent))}, nil
}

func (v *viewTG) SendMessageOpts(_ context.Context, _ int64, text string, _ tg.SendOpts) (tg.Message, error) {
	if v.fail != nil {
		return tg.Message{}, v.fail
	}
	v.sent = append(v.sent, text)
	return tg.Message{MessageID: int64(len(v.sent))}, nil
}

func (v *viewTG) SendMediaGroupExt(context.Context, int64, []tg.InputMediaExt, bool) ([]tg.Message, error) {
	return nil, nil
}

type viewRig struct {
	tg       *viewTG
	sh       *viewShower
	now      time.Time
	cooldown time.Duration
	reports  []int64
}

func newViewRig() *viewRig {
	r := &viewRig{tg: &viewTG{}, now: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC), cooldown: 10 * time.Minute}
	r.sh = &viewShower{
		tg: r.tg, memory: NewMemoryReplay(func() time.Time { return r.now }), now: func() time.Time { return r.now },
		log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		cooldown: func(context.Context) time.Duration { return r.cooldown },
		report: func(_ context.Context, ad viewad.Ad, _, _ int64, _ time.Time) {
			r.reports = append(r.reports, ad.CampaignID)
		},
	}
	return r
}

func adOf(id int64) viewad.Ad {
	return viewad.Ad{CampaignID: id, Text: "banner " + strconv.FormatInt(id, 10)}
}

func TestAUserSeesACampaignOnlyOnce(t *testing.T) {
	r := newViewRig()
	ads := []viewad.Ad{adOf(1)}
	if !r.sh.show(t.Context(), ads, 7, 7) {
		t.Fatal("first view not shown")
	}
	r.now = r.now.Add(time.Hour) // cooldown long over
	if r.sh.show(t.Context(), ads, 7, 7) {
		t.Fatal("same campaign shown twice")
	}
	if len(r.reports) != 1 {
		t.Fatalf("reports = %v", r.reports)
	}
}

func TestACooldownHoldsBackTheNextBannerThenLetsItThrough(t *testing.T) {
	r := newViewRig()
	ads := []viewad.Ad{adOf(1), adOf(2)}
	r.sh.show(t.Context(), ads, 7, 7)
	if r.sh.show(t.Context(), ads, 7, 7) {
		t.Fatal("shown inside the cooldown")
	}
	r.now = r.now.Add(11 * time.Minute)
	if !r.sh.show(t.Context(), ads, 7, 7) || len(r.tg.sent) != 2 || r.tg.sent[1] != "banner 2" {
		t.Fatalf("after the cooldown the next campaign shows: %v", r.tg.sent)
	}
}

func TestAFailedSendIsSkippedAndDoesNotBurnTheCampaign(t *testing.T) {
	r := newViewRig()
	ads := []viewad.Ad{adOf(1)}
	r.tg.fail = errors.New("boom")
	if r.sh.show(t.Context(), ads, 7, 7) || len(r.reports) != 0 {
		t.Fatal("a failed send must report nothing")
	}
	r.tg.fail = nil
	if !r.sh.show(t.Context(), ads, 7, 7) {
		t.Fatal("the campaign and the cooldown were released after the failure")
	}
}

func TestAnUnshowableAdIsSkipped(t *testing.T) {
	r := newViewRig()
	if r.sh.show(t.Context(), []viewad.Ad{{CampaignID: 1}}, 7, 7) {
		t.Fatal("shown")
	}
}

func TestZeroCooldownShowsDifferentCampaignsBackToBack(t *testing.T) {
	r := newViewRig()
	r.cooldown = 0
	ads := []viewad.Ad{adOf(1), adOf(2)}
	r.sh.show(t.Context(), ads, 7, 7)
	if !r.sh.show(t.Context(), ads, 7, 7) {
		t.Fatal("no cooldown, second campaign should show")
	}
}
