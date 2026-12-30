package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/fleet"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/members"
	"github.com/mrjvadi/products/promo/internal/reports"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// wireSwitches ties the parts that read a switch for themselves to it, and
// builds the reports.
func wireSwitches(st *store.Store, peers *members.Members, fl *fleet.Fleet, sw *features.Service, log *slog.Logger) *reports.Reports {
	on := func(key string) func(context.Context) bool {
		return func(ctx context.Context) bool { return sw.On(ctx, key) }
	}
	st.Capped = on(texts.FeatureLimits)
	peers.On = on(texts.FeatureConnected)
	rep := reports.New(st.Pool(), botNames(fl), time.Now, log)
	rep.On = on(texts.FeatureReports)
	rep.Targets = func(ctx context.Context, id int64) ([]string, error) {
		a, err := st.Ad(ctx, int32(id)) //nolint:gosec // an id read from ads
		if err != nil {
			return nil, err
		}
		bots, err := fl.Consumers(ctx)
		if err != nil {
			return nil, err
		}
		return ads.Resolve(a.Target, bots), nil
	}
	return rep
}

func botNames(fl *fleet.Fleet) reports.BotNames {
	return func(ctx context.Context) (map[string]string, error) {
		bots, err := fl.Bots(ctx)
		if err != nil {
			return nil, err
		}
		out := make(map[string]string, len(bots))
		for _, b := range bots {
			out[b.Pair.Address] = "@" + b.Pair.Username
		}
		return out, nil
	}
}

// jobAllowed is which queued steps run with the current switches.
func jobAllowed(sw *features.Service) func(context.Context, jobs.Kind) bool {
	part := map[jobs.Kind]string{jobs.Reply: texts.FeatureReplies, jobs.KeepLast: texts.FeatureKeepLast,
		jobs.Buttons: texts.FeatureChannelBtns, jobs.Reminder: texts.FeatureReminders}
	return func(ctx context.Context, k jobs.Kind) bool {
		key, ok := part[k]
		if !ok {
			key = texts.FeatureBanners
		}
		return sw.On(ctx, key)
	}
}

// switchedStore is the poster's store with premium emoji off when switched off.
type switchedStore struct {
	*store.Store
	sw *features.Service
}

func (s switchedStore) PremiumCapable(ctx context.Context) (bool, error) {
	if !s.sw.On(ctx, texts.FeaturePremium) {
		return false, nil
	}
	return s.Store.PremiumCapable(ctx)
}

// outages notes on the reports that a channel went out of reach or came back,
// and tells the people who run the bot, once for each outage.
type outages struct {
	rep      *reports.Reports
	st       *store.Store
	tell     *botcopy.Notifier
	switches *features.Service
	log      *slog.Logger
}

func (o *outages) channel(ctx context.Context, chat int64, at time.Time, by int64) {
	until, opened, err := o.rep.Lost(ctx, chat, at, by)
	if err != nil {
		o.log.Warn("noting an outage", "chat", chat, "err", err)
		return
	}
	if !opened || !o.switches.On(ctx, texts.FeatureChannelNotice) {
		return
	}
	ch, err := o.st.Channel(ctx, chat)
	if err != nil {
		o.log.Warn("naming a lost channel", "chat", chat, "err", err)
		return
	}
	targets, err := o.st.NotifyTargets(ctx)
	if err != nil {
		o.log.Warn("listing who to tell", "err", err)
	}
	for _, id := range targets {
		o.tell.Notify(ctx, id, botcopy.PostsValid(ch.Title, until))
	}
}

func (o *outages) back(ctx context.Context, chat int64) {
	if err := o.rep.Back(ctx, chat); err != nil {
		o.log.Warn("closing an outage", "chat", chat, "err", err)
	}
}

func (o *outages) ads(ctx context.Context, lost []reports.AdLost) {
	if len(lost) == 0 || !o.switches.On(ctx, texts.FeatureChannelNotice) {
		return
	}
	owners, err := o.st.OwnerIDs(ctx)
	if err != nil {
		o.log.Warn("listing owners", "err", err)
	}
	for _, a := range lost {
		for _, id := range owners {
			o.tell.Notify(ctx, id, botcopy.AdValid(a.Title, a.Until))
		}
	}
}

// timedChannels notes an outage with the moment Telegram reports, before the
// registry looks at the change.
type timedChannels struct {
	*channels.Registry
	lost *outages
}

func (t timedChannels) OnMyChatMember(ctx context.Context, u tg.ChatMemberUpdated) {
	m := u.NewChatMember
	can := m.Status == "creator" || m.Status == "administrator" && m.CanPostMessages
	if u.Chat.Type != "private" && !can {
		t.lost.channel(ctx, u.Chat.ID, time.Unix(u.Date, 0), u.From.ID)
	}
	t.Registry.OnMyChatMember(ctx, u)
}

// keepReports brings the reports up to date and compares the ads' channels
// with what the paired ممبرها administer.
func keepReports(rep *reports.Reports, peers *members.Members, lost *outages, sw *features.Service, log *slog.Logger) func(context.Context) {
	return func(ctx context.Context) {
		if err := rep.Sync(ctx); err != nil && ctx.Err() == nil {
			log.Warn("updating reports", "err", err)
		}
		if sw.On(ctx, texts.FeatureAdPeople) {
			if err := rep.PullStays(ctx, peers); err != nil && ctx.Err() == nil {
				log.Warn("reading stays", "err", err)
			}
		}
		listing, err := peers.Channels(ctx)
		if err != nil || rep.On != nil && !rep.On(ctx) {
			return
		}
		covers := make([]reports.Cover, len(listing.Channels))
		for i, c := range listing.Channels {
			covers[i] = reports.Cover{Chat: c.ChatID, OK: c.OK}
		}
		gone, err := rep.Watch(ctx, covers)
		if err != nil && ctx.Err() == nil {
			log.Warn("watching ad channels", "err", err)
		}
		lost.ads(ctx, gone)
	}
}
