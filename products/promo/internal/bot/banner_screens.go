package bot

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/schedule"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// bannerSpecOf is a banner's settings as an editor sends them back.
func bannerSpecOf(b store.Banner) banner.Spec {
	sp := banner.Spec{Name: b.Name, KeepAsLast: b.KeepAsLast, Pin: b.Pin, DeletePrevious: b.DeletePrevious, Buttons: b.Buttons,
		StayFullCycle: b.Lifetime == 0, LifetimeMinutes: int(b.Lifetime / time.Minute), ReplyMode: b.ReplyMode,
		RepeatEvery: int(b.RepeatEvery / time.Minute), RepeatDelete: int(b.RepeatDelete / time.Minute), Premium: b.Premium}
	for _, r := range b.Replies {
		sp.Replies = append(sp.Replies, banner.ReplySpec{Message: r.Message, Minutes: int(r.Duration / time.Minute), Content: r.Content})
	}
	return sp
}

func rowOf(b store.Banner) texts.BannerRow {
	r := texts.BannerRow{Name: b.Name, KeepAsLast: b.KeepAsLast, Pin: b.Pin, DelPrev: b.DeletePrevious}
	for _, rp := range b.Replies {
		r.Replies = append(r.Replies, int(rp.Duration/time.Minute))
	}
	return r
}

// bannerList pages the banners.
func (b *Bot) bannerList(ctx context.Context, page int) screen {
	all, err := b.cfg.Banners.Store.Banners(ctx)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	p := b.words(ctx)
	if len(all) == 0 {
		return screen{texts.NoBanners(p), keyboard(row(styled(btn(p.T(texts.BtnAddContent), bcb(cbBNew, "")), "primary")), navRow(p, bcb(cbBMenu, "")))}
	}
	pages := (len(all) + pageSize - 1) / pageSize
	page = max(0, min(page, pages-1))
	var rows [][]tg.InlineKeyboardButton
	for _, x := range all[page*pageSize : min(len(all), (page+1)*pageSize)] {
		rows = append(rows, row(btn(rowOf(x).Label(p), bcb(cbBView, strconv.Itoa(int(x.ID))))))
	}
	if pager := bannerPager(p, page, pages, cbBList); pager != nil {
		rows = append(rows, pager)
	}
	return screen{p.T(texts.BannerListTitle), keyboard(append(rows, navRow(p, bcb(cbBMenu, "")))...)}
}

// bannerPager is the previous/next buttons of a list, nil for one page.
func bannerPager(p texts.Printer, page, pages int, code rune) []tg.InlineKeyboardButton {
	if pages <= 1 {
		return nil
	}
	var r []tg.InlineKeyboardButton
	if page > 0 {
		r = append(r, btn(p.T(texts.BtnPagePrev), bcb(code, strconv.Itoa(page-1))))
	}
	if page < pages-1 {
		r = append(r, btn(p.T(texts.BtnPageNext), bcb(code, strconv.Itoa(page+1))))
	}
	return r
}

// bannerView is one banner with its three switches.
func (b *Bot) bannerView(ctx context.Context, id int32) screen {
	x, err := b.cfg.Banners.Store.Banner(ctx, id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			b.noteErr(err)
		}
		return b.busy(ctx, bcb(cbBList, "0"))
	}
	r, sid := rowOf(x), strconv.Itoa(int(id))
	r.Mode = b.modeOf(ctx, x)
	p := b.words(ctx)
	rows := [][]tg.InlineKeyboardButton{
		row(btn(texts.Switch(p, texts.BtnKeepLast, x.KeepAsLast), bcb(cbBToggle, sid+":k"))),
		row(btn(texts.Switch(p, texts.BtnPin, x.Pin), bcb(cbBToggle, sid+":p"))),
		row(btn(texts.Switch(p, texts.BtnDelPrev, x.DeletePrevious), bcb(cbBToggle, sid+":d"))),
	}
	rows = append(rows, modeRows(p, sid, r.Mode)...)
	return screen{r.Detail(p), keyboard(append(rows, row(btn(p.T(texts.BtnAddReply), bcb(cbBPick, sid))), navRow(p, bcb(cbBList, "0")))...)}
}

// toggle changes one of a banner's choices on the banner as it is now: the
// three switches flip, the others go to their next preset.
func (b *Bot) toggle(ctx context.Context, arg string) (string, *screen) {
	idStr, which, _ := strings.Cut(arg, ":")
	n, err := strconv.Atoi(idStr)
	if err != nil {
		return "", nil
	}
	id := int32(n) //nolint:gosec // an id out of range finds no banner
	st := b.cfg.Banners.Store
	p := b.words(ctx)
	answer := texts.Updated
	cur, err := st.Banner(ctx, id)
	if err == nil {
		sp := bannerSpecOf(cur)
		switch which {
		case "k":
			sp.KeepAsLast = !sp.KeepAsLast
		case "p":
			sp.Pin = !sp.Pin
		case "d":
			sp.DeletePrevious = !sp.DeletePrevious
		default:
			applyToggle(&sp, which)
		}
		if answer, err = b.afterToggle(ctx, cur, sp, which); err == nil {
			_, err = st.UpdateBanner(ctx, cur.ID, cur.Version, sp)
		}
	}
	switch {
	case err == nil:
	case errors.Is(err, errTooLong):
		return p.T(texts.LifetimeTooLong), nil
	case errors.Is(err, store.ErrStale):
		return p.T(texts.Stale), nil
	default:
		b.log.Warn("changing a banner", "err", err)
		return p.T(texts.Busy), nil
	}
	s := b.bannerView(ctx, id)
	return p.T(answer), &s
}

// afterToggle checks what a change needs before it is saved and picks the
// sentence to answer with: a stay longer than a campaign's cycle is refused
// (as an answer, not an error), and premium on a bot that cannot says so.
func (b *Bot) afterToggle(ctx context.Context, cur store.Banner, sp banner.Spec, which string) (string, error) {
	switch which {
	case "l":
		ok, err := b.lifetimeFits(ctx, cur.ID, sp.LifetimeMinutes)
		if err == nil && !ok {
			err = errTooLong
		}
		return texts.Updated, err
	case "x":
		if sp.Premium && !b.premiumCapable(ctx) {
			return texts.PremiumNotCapable, nil
		}
	}
	return texts.Updated, nil
}

// campaignList pages the campaigns.
func (b *Bot) campaignList(ctx context.Context, page int) screen {
	all, err := b.cfg.Banners.Store.Campaigns(ctx)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	p := b.words(ctx)
	if len(all) == 0 {
		return b.say(ctx, texts.NoCampaigns, bcb(cbBMenu, ""))
	}
	pages := (len(all) + pageSize - 1) / pageSize
	page = max(0, min(page, pages-1))
	var rows [][]tg.InlineKeyboardButton
	for _, c := range all[page*pageSize : min(len(all), (page+1)*pageSize)] {
		rows = append(rows, row(btn(campaignRow(c).Label(p), bcb(cbBCamp, strconv.Itoa(int(c.ID))))))
	}
	if pager := bannerPager(p, page, pages, cbBCamps); pager != nil {
		rows = append(rows, pager)
	}
	return screen{p.T(texts.CampaignsTitle), keyboard(append(rows, navRow(p, bcb(cbBMenu, "")))...)}
}

func campaignRow(c store.Campaign) texts.CampaignRow {
	return texts.CampaignRow{Name: c.Name, State: string(c.State), Banners: len(c.BannerIDs), Channels: len(c.Chats) + len(c.Tags),
		Interval: int(c.Interval / time.Minute)}
}

// campaignView is one campaign with the buttons its state allows.
func (b *Bot) campaignView(ctx context.Context, id int32) screen {
	c, err := b.cfg.Banners.Store.Campaign(ctx, id)
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			b.noteErr(err)
		}
		return b.busy(ctx, bcb(cbBCamps, "0"))
	}
	sid := strconv.Itoa(int(id))
	p := b.words(ctx)
	var rows [][]tg.InlineKeyboardButton
	switch c.State {
	case banner.Running:
		rows = append(rows, row(btn(p.T(texts.BtnPause), bcb(cbBPause, sid))))
	case banner.Paused, banner.Draft:
		rows = append(rows, row(styled(btn(p.T(texts.BtnResume), bcb(cbBResume, sid)), "success")))
	}
	return screen{campaignRow(c).Detail(p), keyboard(append(rows, navRow(p, bcb(cbBCamps, "0")))...)}
}

// changeCampaign pauses or resumes the campaign as it is right now.
func (b *Bot) changeCampaign(ctx context.Context, id int32, act banner.Action) (string, *screen) {
	st := b.cfg.Banners.Store
	cur, err := st.Campaign(ctx, id)
	if err == nil {
		_, err = st.ChangeCampaignState(ctx, id, cur.Version, act)
	}
	switch {
	case err == nil:
	case errors.Is(err, store.ErrStale), errors.Is(err, banner.ErrBadTransition):
		return b.words(ctx).T(texts.Stale), nil
	default:
		b.log.Warn("changing a campaign", "campaign", id, "err", err)
		return b.words(ctx).T(texts.Busy), nil
	}
	s := b.campaignView(ctx, id)
	return b.words(ctx).T(texts.Updated), &s
}

// channelsScreen lists the channels and, for the ones out of reach, why.
func (b *Bot) channelsScreen(ctx context.Context) screen {
	chs, err := b.cfg.Banners.Store.Channels(ctx)
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	if len(chs) == 0 {
		return b.say(ctx, texts.NoChannels, bcb(cbBMenu, ""))
	}
	p := b.words(ctx)
	var sb strings.Builder
	sb.WriteString(p.T(texts.ChannelsTitle) + "\n")
	for _, c := range chs {
		missing := c.Missing()
		if !c.OK() && c.Reason != "" {
			missing = append([]string{c.Reason}, missing...)
		}
		sb.WriteString("\n" + texts.ChannelLine(p, c.Title, c.OK() && len(missing) == 0, missing))
	}
	return screen{sb.String(), keyboard(navRow(p, bcb(cbBMenu, "")))}
}

// timelineScreen is one day of sends, offset days from today.
func (b *Bot) timelineScreen(ctx context.Context, offset int) screen {
	loc := schedule.Tehran()
	today := b.now().In(loc)
	day := time.Date(today.Year(), today.Month(), today.Day()+offset, 0, 0, 0, 0, loc)
	entries, err := b.cfg.Banners.Days.Day(ctx, day, day.AddDate(0, 0, 1), jobs.Filter{})
	if err != nil {
		b.noteErr(err)
		return b.busy(ctx, bcb(cbBMenu, ""))
	}
	const shown = 15
	lines := make([]texts.TimelineLine, 0, shown)
	for _, e := range entries[:min(len(entries), shown)] {
		lines = append(lines, texts.TimelineLine{At: e.At.In(loc), End: e.End.In(loc), Banner: e.BannerName, Channel: e.ChatTitle,
			State: e.State, Projected: e.State == jobs.Projected})
	}
	prev, next := strconv.Itoa(offset-1), strconv.Itoa(offset+1)
	p := b.words(ctx)
	return screen{texts.Timeline(p, texts.DayLabel(p, offset, day), lines, len(entries)-len(lines)), keyboard(
		row(btn(p.T(texts.BtnPrevDay), bcb(cbBDay, prev)), btn(p.T(texts.BtnToday), bcb(cbBDay, "0")), btn(p.T(texts.BtnNextDay), bcb(cbBDay, next))),
		navRow(p, bcb(cbBMenu, "")))}
}
