package bot

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/admin"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// BannerStore is what the banner screens read and write; *store.Store implements it.
type BannerStore interface {
	Banners(ctx context.Context) ([]store.Banner, error)
	Banner(ctx context.Context, id int32) (store.Banner, error)
	CreateBanner(ctx context.Context, source, main int64, spec banner.Spec, by int64) (store.Banner, error)
	UpdateBanner(ctx context.Context, id int32, version int64, spec banner.Spec) (store.Banner, error)
	AddReply(ctx context.Context, id int32, message int64, minutes int, content banner.Content) (store.Banner, error)
	PremiumState(ctx context.Context) (store.Premium, error)
	Campaigns(ctx context.Context, states ...banner.State) ([]store.Campaign, error)
	Campaign(ctx context.Context, id int32) (store.Campaign, error)
	ChangeCampaignState(ctx context.Context, id int32, version int64, act banner.Action) (store.Campaign, error)
	Channels(ctx context.Context) ([]store.Channel, error)
}

// Days lists the sends of a day; *jobs.Timeline implements it.
type Days interface {
	Day(ctx context.Context, from, to time.Time, f jobs.Filter) ([]jobs.Entry, error)
}

// ChannelEvents learns the bot's own standing in chats; *channels.Registry implements it.
type ChannelEvents interface {
	OnMyChatMember(ctx context.Context, u tg.ChatMemberUpdated)
}

// PostEvents reacts to posts in channels; *poster.Poster implements it.
type PostEvents interface {
	OnChannelPost(ctx context.Context, m tg.Message)
}

// Banners is the banner side of the bot. Without it the bot is the join-button
// bot of phase one and asks Telegram for nothing else.
type Banners struct {
	Store    BannerStore
	Days     Days
	Channels ChannelEvents
	Posts    PostEvents
	// Premium runs the premium test; without it «بررسی پرمیوم» does nothing.
	Premium PremiumChecker
}

// Callback data of the banner screens: "B", a letter, an argument.
const (
	cbBMenu     = 'm'
	cbBList     = 'b' // + page
	cbBView     = 'v' // + banner id
	cbBToggle   = 't' // + banner id ":" k|p|d
	cbBNew      = 'n'
	cbBMode     = 'k' // + n|s|r
	cbBPick     = 'p' // + banner id
	cbBDuration = 'd' // + minutes
	cbBDone     = 'f'
	cbBCamps    = 'c' // + page
	cbBCamp     = 'u' // + campaign id
	cbBPause    = 'z' // + campaign id
	cbBResume   = 'r' // + campaign id
	cbBDay      = 'l' // + days from today
	cbBChannels = 'h'
)

func bcb(code rune, arg string) string { return "B" + string(code) + arg }

// canBanners reports whether the admin may use the banner screens.
func canBanners(a admin.Admin) bool { return a.Can(admin.Banners) || a.Can(admin.Channels) }

// routeBanners handles the buttons whose data starts with B.
func (b *Bot) routeBanners(ctx context.Context, a admin.Admin, data string) (string, *screen) {
	if b.cfg.Banners == nil || len(data) < 2 {
		return "", nil
	}
	show := func(s screen) (string, *screen) { return "", &s }
	code, arg := rune(data[1]), data[2:]
	if code == cbBChannels && canBanners(a) {
		return show(b.channelsScreen(ctx))
	}
	if !a.Can(admin.Banners) {
		return b.words(ctx).T(texts.NoPermission), nil
	}
	if code == cbBMenu {
		b.contentDrop(ctx, a.TelegramID)
		return show(b.bannersHome(ctx))
	}
	if t, sc, done := b.routeBannerPages(ctx, code, arg); done {
		return t, sc
	}
	return b.routeContent(ctx, a, code, arg)
}

// bannersHome is the banner menu.
func (b *Bot) bannersHome(ctx context.Context) screen {
	st := b.cfg.Banners.Store
	bs, err := st.Banners(ctx)
	cs, err2 := st.Campaigns(ctx)
	chs, err3 := st.Channels(ctx)
	if err != nil || err2 != nil || err3 != nil {
		b.noteErr(errors.Join(err, err2, err3))
		return b.busy(ctx, "")
	}
	running, lost := 0, 0
	for _, c := range cs {
		if c.State == banner.Running {
			running++
		}
	}
	for _, c := range chs {
		if !c.OK() || len(c.Missing()) > 0 {
			lost++
		}
	}
	p := b.words(ctx)
	return screen{texts.BannersHome(p, len(bs), running, len(chs), lost), keyboard(
		row(styled(btn(p.T(texts.BtnAddContent), bcb(cbBNew, "")), "primary")),
		row(btn(p.T(texts.BtnBannerList), bcb(cbBList, "0")), btn(p.T(texts.BtnCampaigns), bcb(cbBCamps, "0"))),
		row(btn(p.T(texts.BtnTimeline), bcb(cbBDay, "0")), btn(p.T(texts.BtnChannels), bcb(cbBChannels, ""))),
		navRow(p, ""))}
}

// routeBannerPages handles the buttons that show a list or a page; done is
// false for the ones that belong to the add-content flow.
func (b *Bot) routeBannerPages(ctx context.Context, code rune, arg string) (string, *screen, bool) {
	n, _ := strconv.Atoi(arg)
	show := func(s screen) (string, *screen, bool) { return "", &s, true }
	id := int32(n) //nolint:gosec // an id out of range finds no banner or campaign
	switch code {
	case cbBList:
		return show(b.bannerList(ctx, n))
	case cbBView:
		return show(b.bannerView(ctx, id))
	case cbBCamps:
		return show(b.campaignList(ctx, n))
	case cbBCamp:
		return show(b.campaignView(ctx, id))
	case cbBDay:
		return show(b.timelineScreen(ctx, n))
	case cbBPremPick:
		return show(b.premiumPick(ctx))
	case cbBPremRun:
		return "", b.premiumRun(ctx, arg), true
	case cbBToggle:
		t, sc := b.toggle(ctx, arg)
		return t, sc, true
	case cbBPause:
		t, sc := b.changeCampaign(ctx, id, banner.Pause)
		return t, sc, true
	case cbBResume:
		t, sc := b.changeCampaign(ctx, id, banner.Resume)
		return t, sc, true
	}
	return "", nil, false
}
