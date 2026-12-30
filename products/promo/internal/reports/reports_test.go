package reports_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"

	"github.com/mrjvadi/products/kit/channels"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/promo/internal/ads"
	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/reports"
	"github.com/mrjvadi/products/promo/internal/store"
	"github.com/mrjvadi/products/promo/internal/worldtest"
)

const chat = int64(-1001234567890)

type rig struct {
	t   *testing.T
	ctx context.Context
	w   *worldtest.World
	s   *store.Store
	rep *reports.Reports
	now time.Time
}

func setup(t *testing.T) *rig {
	t.Helper()
	w := worldtest.New(t)
	r := &rig{t: t, ctx: context.Background(), w: w, s: w.Store, now: time.Now().Truncate(time.Second)}
	r.rep = reports.New(w.Store.Pool(), func(context.Context) (map[string]string, error) { return nil, nil },
		func() time.Time { return r.now }, worldtest.Quiet())
	return r
}

func (r *rig) must(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) count(sql string, args ...any) (n int) {
	r.t.Helper()
	r.must(r.s.Pool().QueryRow(r.ctx, sql, args...).Scan(&n))
	return n
}

func (r *rig) run(subject string) runreport.Run {
	r.t.Helper()
	run, err := r.rep.Runs.Latest(r.ctx, subject)
	r.must(err)
	return run
}

func (r *rig) report(subject string) runreport.Report {
	r.t.Helper()
	got, err := r.rep.Runs.Report(r.ctx, r.run(subject).ID, runreport.Visible{}, r.rep.Metrics(r.run(subject)))
	r.must(err)
	return got
}

// ad makes a running ad with one named link and 3 joins through it.
func (r *rig) ad() ads.Ad {
	r.t.Helper()
	sp, err := ads.Spec{ChatID: chat, Title: "خبر", URL: "https://t.me/news", Target: ads.Target{Kind: ads.TargetAll}, StopAfterJoins: 10}.Normalize()
	r.must(err)
	a, err := r.s.CreateAd(r.ctx, sp, 1)
	r.must(err)
	a, err = r.s.ChangeState(r.ctx, a.ID, a.Version, ads.Resume, r.now.UnixMilli())
	r.must(err)
	bot := r.w.AddBot("bot1", "uploader").Self.Address
	_, err = r.s.BotNum(r.ctx, bot) // as the first plan of a bot does
	r.must(err)
	r.must(r.s.SaveInvite(r.ctx, store.Invite{Ad: a.ID, Bot: bot, Name: "p1b1", URL: "https://t.me/+p1b1"}))
	r.must(r.s.SetJoins(r.ctx, "p1b1", r.now.UTC().Format(time.DateOnly), 3, 0))
	return a
}

// sent makes a running campaign of one banner and one send of it on display.
func (r *rig) sent() (store.Banner, store.Campaign, int64) {
	r.t.Helper()
	rights := channels.Rights{InviteUsers: true, PostMessages: true, EditMessages: true, DeleteMessage: true}
	_, err := r.s.Registry().Observe(r.ctx, channels.Observation{ChatID: chat, Title: "کانال خبر", OK: true, IsAdmin: true, Rights: rights, By: 1, At: r.now})
	r.must(err)
	b, err := r.s.CreateBanner(r.ctx, 7, 40, banner.Spec{Name: "بنر اول"}, 1)
	r.must(err)
	c, err := r.s.CreateCampaign(r.ctx, banner.CampaignSpec{Name: "پاییز", IntervalMinutes: 30, Banners: []int32{b.ID}, Chats: []int64{chat},
		Windows: []linkv1.Window{{Days: 0x7f}}, MaxSends: 2}, 1)
	r.must(err)
	c, err = r.s.ChangeCampaignState(r.ctx, c.ID, c.Version, banner.Resume)
	r.must(err)
	ok, err := r.s.Reserve(r.ctx, jobs.NewReservation{Campaign: c.ID, Banner: b.ID, Chat: chat, At: r.now, End: r.now.Add(time.Hour), Next: r.now})
	r.must(err)
	open, err := r.s.OpenReservations(r.ctx)
	r.must(err)
	if !ok || len(open) != 1 {
		r.t.Fatal(ok, open)
	}
	id := open[0].ID
	r.must(r.s.WithReservation(r.ctx, id, func(ctx context.Context, l jobs.Locked) error {
		return l.Save(ctx, jobs.Progress{State: "live", Main: 55, ReplyIndex: -1, NewPosted: []int64{55}})
	}))
	return b, c, id
}

func subject(kind string, ids ...int64) string {
	for _, id := range ids {
		kind += ":" + strconv.FormatInt(id, 10)
	}
	return kind
}

func TestEveryButtonAndBotHasItsOwnReportAndTheDetailsOutliveTheAd(t *testing.T) {
	r := setup(t)
	a := r.ad()
	r.must(r.rep.Sync(r.ctx))
	r.must(r.rep.Sync(r.ctx))
	ad, bot := r.report(subject("ad", int64(a.ID))), r.report(subject("adbot", int64(a.ID), 1))
	if ad.ID == bot.ID || ad.Joined == nil || *ad.Joined != 3 || bot.Joined == nil || *bot.Joined != 3 {
		t.Fatal(ad.ID, ad.Joined, bot.ID, bot.Joined)
	}
	if ad.Viewers != nil || ad.Left != nil || len(ad.Chart) != 1 || len(ad.Parts) != 1 || r.count("select count(*) from report_runs") != 2 {
		t.Fatal(ad.Viewers, ad.Left, ad.Chart, ad.Parts)
	}
	for _, sql := range []string{"delete from ad_invites", "delete from ad_daily_joins", "truncate ad_daily_joins"} {
		if _, err := r.s.Pool().Exec(r.ctx, sql); err == nil {
			t.Fatal("the application may not run: " + sql)
		}
	}
	a, err := r.s.ChangeState(r.ctx, a.ID, a.Version, ads.End, r.now.UnixMilli())
	r.must(err)
	r.must(r.s.DeleteAd(r.ctx, a.ID))
	r.must(r.rep.Sync(r.ctx))
	list, err := r.s.Archive(r.ctx)
	r.must(err)
	if len(list) != 1 || r.rep.IDOf(r.ctx, list[0].Kind, list[0].ID) != ad.ID || r.run(subject("ad", int64(a.ID))).EndedAt == nil {
		t.Fatal(list)
	}
	// What the released version runs: a plain delete of the ad.
	_, err = r.s.Pool().Exec(r.ctx, "delete from ads where id = $1", a.ID)
	r.must(err)
	for _, table := range []string{"ad_invites", "ad_daily_joins", "ad_history"} {
		if r.count("select count(*) from "+table) != 1 {
			t.Fatal("lost: " + table)
		}
	}
	list, err = r.s.Archive(r.ctx)
	r.must(err)
	if len(list) != 1 || list[0].Name != "خبر" {
		t.Fatal(list)
	}
}

func TestABannerIsReportedPerCampaignBannerAndChannelAndStaysAfterRemoval(t *testing.T) {
	r := setup(t)
	b, c, id := r.sent()
	r.must(r.rep.Sync(r.ctx))
	post := r.report(subject("post", int64(b.ID), chat))
	if post.Sends != 1 || len(post.Posts) != 1 || post.Posts[0].Status != runreport.PostLive || post.Viewers != nil || post.Joined != nil {
		t.Fatal(post.Sends, post.Posts, post.Viewers)
	}
	p := post.Posts[0]
	if p.Chat != "کانال خبر" || p.Link != "https://t.me/c/1234567890/55" || p.Remaining == nil {
		t.Fatal(p.Chat, p.Link, p.Remaining)
	}
	for _, s := range []string{subject("banner", int64(b.ID)), subject("campaign", int64(c.ID))} {
		if got := r.report(s); got.Sends != 1 || got.ID == post.ID {
			t.Fatal(s, got.Sends)
		}
	}
	for _, sql := range []string{"delete from banner_posts", "truncate banner_posts"} {
		if _, err := r.s.Pool().Exec(r.ctx, sql); err == nil {
			t.Fatal("the application may not run: " + sql)
		}
	}
	// The released version deletes rows; the send stays.
	_, err := r.s.Pool().Exec(r.ctx, "delete from reservations where id = $1", id)
	r.must(err)
	c, err = r.s.ChangeCampaignState(r.ctx, c.ID, c.Version, banner.End)
	r.must(err)
	r.must(r.s.DeleteCampaign(r.ctx, c.ID))
	r.must(r.s.DeleteBanner(r.ctx, b.ID))
	r.must(r.rep.Sync(r.ctx))
	if r.count("select count(*) from banner_posts") != 1 || r.run(subject("post", int64(b.ID), chat)).EndedAt == nil {
		t.Fatal("the send must stay and its run end")
	}
}

func TestTheFiguresAreGoodUntilTheBotLeftAndTheOutageClosesOnReturn(t *testing.T) {
	r := setup(t)
	b, _, _ := r.sent()
	r.must(r.rep.Sync(r.ctx))
	left := r.now.Add(10 * time.Minute)
	r.now = r.now.Add(30 * time.Minute)
	until, opened, err := r.rep.Lost(r.ctx, chat, left, 9)
	r.must(err)
	if !opened || !until.Equal(left) {
		t.Fatal(opened, until, left)
	}
	if _, again, err := r.rep.Lost(r.ctx, chat, r.now, 9); err != nil || again {
		t.Fatal(again, err)
	}
	post := r.report(subject("post", int64(b.ID), chat))
	if s := post.Posts[0].Seconds; s == nil || *s > int64((11*time.Minute)/time.Second) {
		t.Fatal("time on the channel stops at the outage", post.Posts[0].Seconds)
	}
	r.must(r.rep.Back(r.ctx, chat))
	if n := r.count("select count(*) from report_gaps where closed_at is null"); n != 0 {
		t.Fatal(n)
	}
}

func TestAnAdChannelNoLongerCoveredIsAnOutageAndAnUnlistedOneIsNot(t *testing.T) {
	r := setup(t)
	a := r.ad()
	r.must(r.rep.Sync(r.ctx))
	if lost, err := r.rep.Watch(r.ctx, nil); err != nil || len(lost) != 0 {
		t.Fatal(lost, err)
	}
	lost, err := r.rep.Watch(r.ctx, []reports.Cover{{Chat: chat}})
	r.must(err)
	if len(lost) != 1 || lost[0].Title != a.Title {
		t.Fatal(lost)
	}
	if again, err := r.rep.Watch(r.ctx, []reports.Cover{{Chat: chat}}); err != nil || len(again) != 0 {
		t.Fatal(again, err)
	}
	_, err = r.rep.Watch(r.ctx, []reports.Cover{{Chat: chat, OK: true}})
	r.must(err)
	if n := r.count("select count(*) from report_gaps where closed_at is null"); n != 0 {
		t.Fatal(n)
	}
}

func TestTheSendLimitAndStartApplyOnlyWhileLimitsAreOn(t *testing.T) {
	r := setup(t)
	b, c, _ := r.sent()
	reserve := func(after time.Duration) bool {
		at := r.now.Add(after)
		ok, err := r.s.Reserve(r.ctx, jobs.NewReservation{Campaign: c.ID, Banner: b.ID, Chat: chat, At: at, End: at.Add(time.Hour), Next: at})
		r.must(err)
		return ok
	}
	if !reserve(time.Hour) || reserve(2*time.Hour) {
		t.Fatal("two sends are allowed")
	}
	r.s.Capped = func(context.Context) bool { return false }
	if !reserve(2 * time.Hour) {
		t.Fatal("no cap while limits are off")
	}
	r.s.Capped = nil
	_, err := r.s.Pool().Exec(r.ctx, "update reservations set state = 'done'")
	r.must(err)
	ended, err := r.s.EndExpiredCampaigns(r.ctx, r.now)
	r.must(err)
	r.must(r.rep.Sync(r.ctx))
	run := r.run(subject("campaign", int64(c.ID)))
	if len(ended) != 1 || run.EndReason != runreport.EndSends {
		t.Fatal(ended, run.EndReason)
	}
}

func TestAReportIsNotSharedUntilAnAdminSharesItAndRecordingCanBeOff(t *testing.T) {
	r := setup(t)
	a := r.ad()
	off := true
	r.rep.On = func(context.Context) bool { return !off }
	r.must(r.rep.Sync(r.ctx))
	if r.count("select count(*) from report_runs") != 0 {
		t.Fatal("recording is off")
	}
	off = false
	r.must(r.rep.Sync(r.ctx))
	id := r.run(subject("ad", int64(a.ID))).ID
	reader := reports.Reader{Reports: r.rep, Settings: r.s, Zone: time.UTC}
	read := func(admin, sharing bool) bool {
		text, ok, err := reader.Read(r.ctx, id, admin, sharing)
		r.must(err)
		return ok && strings.Contains(text, id)
	}
	if !read(true, false) || read(false, true) {
		t.Fatal("private until shared")
	}
	r.must(r.rep.Runs.Share(r.ctx, id, true))
	if !read(false, true) || read(false, false) {
		t.Fatal("shared reports need the switch too")
	}
}
