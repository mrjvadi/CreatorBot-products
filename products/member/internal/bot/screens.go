package bot

import (
	"context"
	"strconv"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/member/internal/settings"
	"github.com/mrjvadi/products/member/internal/store"
	"github.com/mrjvadi/products/member/internal/texts"
)

// Callback data. The numbers are chat ids (negative) or page numbers.
const (
	cbHome     = "h"
	cbStats    = "s"
	cbBots     = "b"
	cbChannels = "cs:" // + page, 0-based
	cbChannel  = "c:"  // + chat id
	cbToggle   = "t:"  // + chat id
	cbRecheck  = "r:"  // + chat id
	cbLang     = "lg"  // the picker; "lg:" + code is a choice
)

const pageSize = 6

func (b *Bot) startChannelURL() string {
	return "https://t.me/" + b.cfg.Username + "?startchannel&admin=invite_users"
}

// homeScreen is the main menu: counts, one health line, the five doors.
func (b *Bot) homeScreen(ctx context.Context) screen {
	p := b.words(ctx)
	h := texts.Home{BusUp: b.cfg.BusUp()}
	if cs, err := b.st.Channels(ctx); err != nil {
		b.noteErr(err)
	} else {
		h.Channels = len(cs)
		for _, c := range cs {
			if !c.OK() {
				h.Lost++
			}
		}
	}
	if b.cfg.Paired != nil {
		if names, err := b.cfg.Paired(ctx); err == nil {
			h.Bots = len(names)
		}
	}
	rows := [][]tg.InlineKeyboardButton{
		row(link(p.T(texts.BtnAddChannel), b.startChannelURL(), "primary")),
		row(btn(p.T(texts.BtnChannels), cbChannels+"0"), btn(p.T(texts.BtnBots), cbBots)),
		nil,
	}
	if b.cfg.Features.On(ctx, settings.FeatureStats) {
		rows[2] = row(btn(p.T(texts.BtnStats), cbStats))
	}
	if b.cfg.PanelURL != "" {
		rows[2] = append(rows[2], link(p.T(texts.BtnPanel), b.cfg.PanelURL, ""))
	}
	if len(rows[2]) == 0 {
		rows = rows[:2]
	}
	if b.offers(ctx) {
		rows = append(rows, b.langButton(ctx))
	}
	text := h.Text(p)
	if !b.cfg.Features.On(ctx, settings.FeatureBot) {
		text += "\n\n" + p.T(texts.Paused)
	}
	return screen{text, keyboard(rows...)}
}

// channelsScreen lists the channels, pageSize to a page.
func (b *Bot) channelsScreen(ctx context.Context, page int) screen {
	p := b.words(ctx)
	cs, err := b.st.Channels(ctx)
	if err != nil {
		b.noteErr(err)
		return screen{p.T(texts.Busy), keyboard(navRow(p, ""))}
	}
	if len(cs) == 0 {
		return screen{texts.NoChannels(p), keyboard(row(link(p.T(texts.BtnAddChannel), b.startChannelURL(), "primary")), navRow(p, ""))}
	}
	pages := (len(cs) + pageSize - 1) / pageSize
	page = max(0, min(page, pages-1))
	var rows [][]tg.InlineKeyboardButton
	for _, c := range cs[page*pageSize : min(len(cs), (page+1)*pageSize)] {
		rows = append(rows, row(btn(texts.RowLabel(p, texts.ChannelRow{Title: c.Title, OK: c.OK()}), cbChannel+strconv.FormatInt(c.ChatID, 10))))
	}
	if pager := pagerRow(p, page, pages); pager != nil {
		rows = append(rows, pager)
	}
	rows = append(rows, navRow(p, ""))
	return screen{texts.ChannelList(p, page+1, pages), keyboard(rows...)}
}

func pagerRow(p texts.Printer, page, pages int) []tg.InlineKeyboardButton {
	var r []tg.InlineKeyboardButton
	if page > 0 {
		r = append(r, btn(p.T(texts.BtnPrev), cbChannels+strconv.Itoa(page-1)))
	}
	if page < pages-1 {
		r = append(r, btn(p.T(texts.BtnNext), cbChannels+strconv.Itoa(page+1)))
	}
	return r
}

// channelScreen is one channel: state, the request rule, today's numbers.
func (b *Bot) channelScreen(ctx context.Context, chatID int64, canEdit bool) screen {
	p := b.words(ctx)
	c, err := b.st.Channel(ctx, chatID)
	if err != nil {
		return screen{p.T(texts.Busy), keyboard(navRow(p, cbChannels+"0"))}
	}
	today, err := b.st.Today(ctx, b.now())
	if err != nil {
		b.noteErr(err)
	}
	d := today[chatID]
	v := texts.Channel{Title: c.Title, Username: c.Username, OK: c.OK(), Reason: c.Reason, AcceptRequests: c.AcceptRequests,
		Joined: d.Joined, Left: d.Left, Requested: d.Requested, NoStats: !b.cfg.Features.On(ctx, settings.FeatureStats)}
	id := strconv.FormatInt(chatID, 10)
	var rows [][]tg.InlineKeyboardButton
	if canEdit {
		if b.cfg.Features.On(ctx, settings.FeatureAcceptRequests) {
			rows = append(rows, row(btn(p.T(texts.ToggleKey(c.AcceptRequests)), cbToggle+id)))
		}
		rows = append(rows, row(btn(p.T(texts.BtnRecheck), cbRecheck+id)))
	}
	if u := c.URL(); u != "" {
		rows = append(rows, row(link(p.T(texts.BtnChannelURL), u, "")))
	}
	rows = append(rows, navRow(p, cbChannels+"0"))
	return screen{v.Text(p), keyboard(rows...)}
}

// statsScreen is today and the last seven days, and joins per invite link.
func (b *Bot) statsScreen(ctx context.Context) screen {
	p, now := b.words(ctx), b.now()
	week, err := b.st.Series(ctx, 0, 7, now)
	if err != nil {
		b.noteErr(err)
		return screen{p.T(texts.Busy), keyboard(navRow(p, ""))}
	}
	s := texts.Stats{}
	today := now.UTC().Format("2006-01-02")
	for _, d := range week {
		t := texts.DayTotals{Joined: d.Joined, Left: d.Left, Requested: d.Requested}
		s.Week = sum(s.Week, t)
		if d.Day == today {
			s.Today = t
		}
	}
	if links, err := b.st.LinkTotals(ctx, 7, now); err == nil {
		for _, l := range topLinks(links, 5) {
			s.Links = append(s.Links, texts.LinkTotal{Name: l.Name, Joined: l.Joined})
		}
	}
	return screen{s.Text(p), keyboard(row(btn(p.T(texts.BtnRefresh), cbStats)), navRow(p, ""))}
}

func sum(a, b texts.DayTotals) texts.DayTotals {
	return texts.DayTotals{Joined: a.Joined + b.Joined, Left: a.Left + b.Left, Requested: a.Requested + b.Requested}
}

// topLinks merges the same link name across channels, biggest first.
func topLinks(ls []store.LinkCount, n int) []store.LinkCount {
	byName := map[string]int{}
	var out []store.LinkCount
	for _, l := range ls {
		if i, ok := byName[l.Name]; ok {
			out[i].Joined += l.Joined
			continue
		}
		byName[l.Name] = len(out)
		out = append(out, store.LinkCount{Name: l.Name, Joined: l.Joined})
	}
	for i := 1; i < len(out); i++ { // insertion sort: a handful of rows
		for j := i; j > 0 && out[j].Joined > out[j-1].Joined; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out[:min(n, len(out))]
}

// botsScreen lists the connected bots; connecting is done in the web panel.
func (b *Bot) botsScreen(ctx context.Context) screen {
	p := b.words(ctx)
	var names []string
	if b.cfg.Paired != nil {
		var err error
		if names, err = b.cfg.Paired(ctx); err != nil {
			b.noteErr(err)
			return screen{p.T(texts.Busy), keyboard(navRow(p, ""))}
		}
	}
	rows := [][]tg.InlineKeyboardButton{}
	if b.cfg.PanelURL != "" {
		rows = append(rows, row(link(p.T(texts.BtnPanel), b.cfg.PanelURL, "primary")))
	}
	rows = append(rows, navRow(p, ""))
	return screen{texts.Bots(p, names, b.cfg.PanelURL != ""), keyboard(rows...)}
}
