package main

import (
	"context"
	"math/rand/v2"
	"time"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/kit/features"
	"github.com/mrjvadi/products/kit/run"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/bot"
	"github.com/mrjvadi/products/promo/internal/botcopy"
	"github.com/mrjvadi/products/promo/internal/helper"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/poster"
	"github.com/mrjvadi/products/promo/internal/premium"
	"github.com/mrjvadi/products/promo/internal/texts"
)

// bannerParts is what the banner side hands to the bot and the panel.
type bannerParts struct {
	reg      *channels.Registry
	timeline *jobs.Timeline
	bot      *bot.Banners
	premium  *premium.Checker
	refused  *jobs.Refusals
	helper   *helper.Engine // nil without a bus or a key: no helper bots
}

// random is the planner's source for the random order. Not for security: a
// banner's turn is not a secret.
func random(n int) int { return rand.IntN(n) } //nolint:gosec // see above

// lostChannel is what the queue does when Telegram says the bot lost a channel:
// ask Telegram who is right; the registry then tells the admins once and stops
// the channel's jobs.
type lostChannel struct{ reg *channels.Registry }

func (l lostChannel) Lost(ctx context.Context, chat int64, _ error) {
	_, _ = l.reg.Recheck(ctx, chat) // a Telegram that does not answer changes nothing
}

// startBanners builds the banner engine and starts its loops: the planner, the
// queue, the channel sweep and the member counts.
func startBanners(p *run.Process, c parts, tell *botcopy.Notifier, switches *features.Service, lost *outages) bannerParts {
	reg := channels.New(c.client, c.st.Registry(), tell, botcopy.Channels{}, channels.Options{Need: banner.Need,
		NoticesOn: func(ctx context.Context) bool { return switches.On(ctx, texts.FeatureChannelNotice) },
		After:     func(ctx context.Context, ch channels.Channel) { lost.back(ctx, ch.ChatID) },
		OnLost: func(ctx context.Context, ch channels.Channel) {
			// Zero: found by a check, unless Telegram said when (see timedChannels).
			lost.channel(ctx, ch.ChatID, time.Time{}, 0)
			if err := c.st.CancelChannelWork(ctx, ch.ChatID); err != nil {
				p.Log.Warn("stopping the work of a lost channel", "chat", ch.ChatID, "err", err)
			}
		}}, c.me.ID, time.Now, p.Log)
	post := poster.New(c.client, switchedStore{c.st, switches}, tell, time.Now, p.Log)
	var helpers *helper.Engine
	client := helper.NewClient(c.bus, p.Inst.InstanceID, c.st, c.box, p.Log)
	if helpers = helper.NewEngine(client, c.client, func(ctx context.Context) bool {
		return switches.On(ctx, texts.FeatureHelper) && switches.On(ctx, texts.FeaturePremium)
	}, p.Log); helpers != nil {
		post.UseHelper(helpers) // a nil engine must not become a non-nil Helper
	}
	planner := jobs.NewPlanner(c.st, random, time.Now, p.Log)
	gate := jobs.Gate{Next: post, Cancel: c.st.CancelReservations, Allowed: jobAllowed(switches)}
	exec := jobs.NewExecutor(c.st, gate, jobs.NewLimiter(jobs.DefaultLimits()), lostChannel{reg}, jobs.DefaultConfig(), time.Now, p.Log)
	tl := jobs.NewTimeline(c.st, random, time.Now)

	p.Loops.Go(func() {
		run.Every(p.Ctx, 30*time.Second, func(ctx context.Context) {
			if !switches.On(ctx, texts.FeatureBanners) {
				return
			}
			if err := planner.Tick(ctx); err != nil && ctx.Err() == nil {
				p.Log.Warn("planning banners", "err", err)
			}
		})
	})
	p.Loops.Go(func() { exec.Run(p.Ctx, 2*time.Second, nil) })
	p.Loops.Go(func() { run.EveryAfter(p.Ctx, 15*time.Minute, reg.Sweep) })
	p.Loops.Go(func() {
		run.Every(p.Ctx, 30*time.Minute, func(ctx context.Context) {
			poster.RefreshCounts(ctx, c.client, c.st, time.Now(), p.Log)
		})
	})
	check := premium.New(c.client, c.st, time.Now, p.Log)
	return bannerParts{reg: reg, timeline: tl, premium: check, refused: planner.Refused, helper: helpers,
		bot: &bot.Banners{Store: c.st, Days: tl, Channels: timedChannels{reg, lost}, Posts: post, Premium: check}}
}
