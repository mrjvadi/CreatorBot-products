package bot

import (
	"context"
	"sort"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/texts"
)

const pageSize = 6

func (b *Bot) busy(ctx context.Context, back string) screen { return b.say(ctx, texts.Busy, back) }

// homeScreen is the main menu: counts, one health line, the doors.
func (b *Bot) homeScreen(ctx context.Context) screen {
	h := texts.Home{BusUp: b.cfg.BusUp()}
	if all, err := b.st.Ads(ctx); err != nil {
		b.noteErr(err)
	} else {
		for _, a := range all {
			switch a.State {
			case ads.Active:
				h.Running++
			case ads.Paused, ads.Draft:
				h.Waiting++
			}
		}
	}
	if bots, err := b.fleet.Bots(ctx); err == nil {
		h.Bots = len(bots)
	}
	p := b.words(ctx)
	rows := [][]tg.InlineKeyboardButton{
		row(styled(btn(p.T(texts.BtnNewAd), cbNew), "primary")),
		row(btn(p.T(texts.BtnAds), cbList+"0"), btn(p.T(texts.BtnStats), cbStats)),
		row(btn(p.T(texts.BtnReports), cbReports)),
	}
	if b.cfg.Banners != nil {
		rows = append(rows, row(btn(p.T(texts.BtnBanners), bcb(cbBMenu, ""))))
	}
	if b.cfg.PanelURL != "" {
		rows = append(rows, row(link(p.T(texts.BtnPanel), b.cfg.PanelURL, "")))
	}
	if b.offers(ctx) {
		rows = append(rows, b.langButton(ctx))
	}
	return screen{h.Text(p), keyboard(rows...)}
}

// listScreen lists the ads that are not over first, pageSize to a page.
func (b *Bot) listScreen(ctx context.Context, page int) screen {
	all, err := b.st.Ads(ctx)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, "")
	}
	p := b.words(ctx)
	if len(all) == 0 {
		return screen{texts.NoAds(p), keyboard(row(styled(btn(p.T(texts.BtnNewAd), cbNew), "primary")), navRow(p, ""))}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].State == ads.Ended && all[j].State != ads.Ended })
	pages := (len(all) + pageSize - 1) / pageSize
	page = max(0, min(page, pages-1))
	var rows [][]tg.InlineKeyboardButton
	for _, a := range all[page*pageSize : min(len(all), (page+1)*pageSize)] {
		rows = append(rows, row(btn(texts.AdRow{Title: a.Title, State: string(a.State)}.Label(p), cbAd+itoa(a.ID))))
	}
	if pager := pagerRow(p, page, pages); pager != nil {
		rows = append(rows, pager)
	}
	return screen{texts.List(p, page+1, pages), keyboard(append(rows, navRow(p, ""))...)}
}

func pagerRow(p texts.Printer, page, pages int) []tg.InlineKeyboardButton {
	var r []tg.InlineKeyboardButton
	if page > 0 {
		r = append(r, btn(p.T(texts.BtnPrev), cbList+strconv.Itoa(page-1)))
	}
	if page < pages-1 {
		r = append(r, btn(p.T(texts.BtnNext), cbList+strconv.Itoa(page+1)))
	}
	return r
}

// adScreen is one ad with the buttons that fit its state.
func (b *Bot) adScreen(ctx context.Context, id int32) screen {
	a, err := b.st.Ad(ctx, id)
	if err != nil {
		return b.busy(ctx, cbList+"0")
	}
	totals, err := b.st.AdJoinTotals(ctx)
	if err != nil {
		b.noteErr(err)
	}
	reach := 0
	if bots, err := b.fleet.Bots(ctx); err == nil {
		for _, x := range bots {
			if a.Target.Reaches(x.Consumer()) {
				reach++
			}
		}
	}
	r := texts.AdRow{Title: a.Title, State: string(a.State), Reason: string(a.EndedReason), Mandatory: a.Mandatory,
		Joins: totals[id], Stop: a.StopAfterJoins, Bots: reach, Shown: a.ShownAt(b.now())}
	p := b.words(ctx)
	var rows [][]tg.InlineKeyboardButton
	switch a.State {
	case ads.Active:
		rows = append(rows, row(btn(p.T(texts.BtnPause), cbPause+itoa(id))))
	case ads.Paused, ads.Draft:
		rows = append(rows, row(styled(btn(p.T(texts.BtnResume), cbResume+itoa(id)), "success")))
	}
	if a.State != ads.Ended {
		rows = append(rows, row(btn(p.T(texts.BtnEnd), cbEndAsk+itoa(id))))
	}
	return screen{r.Detail(p), keyboard(append(rows, navRow(p, cbList+"0"))...)}
}

// endScreen asks once more before an ad is ended for good.
func (b *Bot) endScreen(ctx context.Context, id int32) screen {
	a, err := b.st.Ad(ctx, id)
	if err != nil {
		return b.busy(ctx, cbList+"0")
	}
	p := b.words(ctx)
	return screen{texts.ConfirmEnd(p, a.Title), keyboard(
		row(styled(btn(p.T(texts.BtnConfirm), cbEndYes+itoa(id)), "danger")),
		row(btn(p.T(texts.BtnKeep), cbAd+itoa(id))))}
}

// statsScreen is joins today and over the last week, and the best ads.
func (b *Bot) statsScreen(ctx context.Context) screen {
	now := b.now()
	rows, err := b.st.JoinSeries(ctx, 7, now)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, "")
	}
	titles := map[int32]string{}
	if all, err := b.st.Ads(ctx); err == nil {
		for _, a := range all {
			titles[a.ID] = a.Title
		}
	}
	s := texts.Stats{}
	per := map[int32]int{}
	today := now.UTC().Format("2006-01-02")
	for _, d := range rows {
		s.Week += d.Joined
		per[d.Ad] += d.Joined
		if d.Day == today {
			s.Today += d.Joined
		}
	}
	s.Top = topAds(per, titles, 5)
	p := b.words(ctx)
	return screen{s.Text(p), keyboard(row(btn(p.T(texts.BtnRefresh), cbStats)), navRow(p, ""))}
}

func topAds(per map[int32]int, titles map[int32]string, n int) []texts.TopAd {
	var out []texts.TopAd
	for id, j := range per {
		if j > 0 {
			out = append(out, texts.TopAd{Title: titles[id], Joins: j})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Joins > out[j].Joins || out[i].Joins == out[j].Joins && out[i].Title < out[j].Title
	})
	return out[:min(n, len(out))]
}
