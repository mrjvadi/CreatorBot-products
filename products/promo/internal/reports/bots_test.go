package reports_test

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/promoplan"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/promo/internal/ads"
)

func itoa(n int32) string { return strconv.Itoa(int(n)) }

func TestAnOlderMemberAndOlderBotsShowAsNeedingAnUpdateNeverAsZero(t *testing.T) {
	r := setup(t)
	a := r.ad()
	r.must(r.rep.Sync(r.ctx))
	r.must(r.rep.PullStays(r.ctx, r.w.Peers)) // the fake ممبر has no member.stays
	got := r.report("ad:" + itoa(a.ID))
	if got.Viewers != nil || got.StillIn != nil || got.Left != nil || got.Users || got.Joined == nil {
		t.Fatalf("%+v", got)
	}
	for _, key := range []string{runreport.ShowViewers, runreport.ShowLeft, runreport.ShowUsers} {
		if !slices.Contains(got.NeedsUpdate, key) {
			t.Fatal(key, got.NeedsUpdate)
		}
	}
}

func TestStaysAndSightingsFillTheReportAndAreNotCountedTwice(t *testing.T) {
	r := setup(t)
	a := r.ad()
	r.must(r.rep.Sync(r.ctx))
	joined, left := r.now.Add(-time.Hour), r.now.Add(-time.Minute)
	r.w.Member.KeepStays(
		memberlink.Stay{Name: "p1b1", User: 5, Joined: joined.UnixMilli(), Source: runreport.SourceLink},
		memberlink.Stay{Name: "p1b1", User: 6, Joined: joined.UnixMilli(), Left: left.UnixMilli(), Source: runreport.SourceLink},
		memberlink.Stay{Name: "someone", User: 7, Joined: joined.UnixMilli(), Source: runreport.SourceLink})
	var bot string
	r.must(r.s.Pool().QueryRow(r.ctx, "select bot from bot_nums where num = 1").Scan(&bot))
	for range 2 {
		r.must(r.rep.PullStays(r.ctx, r.w.Peers))
		r.must(r.rep.Sighted(r.ctx, bot, []promoplan.Seen{{Button: int64(a.ID), User: 5, At: r.now.UnixMilli()}}))
	}
	if n := r.count("select count(*) from ad_invites where claimed"); n != 1 {
		t.Fatal("the link was not claimed", n)
	}
	for _, sub := range []string{"ad:" + itoa(a.ID), "adbot:" + itoa(a.ID) + ":1"} {
		got := r.report(sub)
		if got.Viewers == nil || *got.Viewers != 1 || got.StillIn == nil || *got.StillIn != 1 || got.Left == nil || *got.Left != 1 || !got.Users {
			t.Fatalf("%s: %+v", sub, got)
		}
		if len(got.NeedsUpdate) != 0 || len(got.Chart) == 0 {
			t.Fatalf("%s: %+v", sub, got)
		}
		days := map[string]bool{}
		for _, d := range got.Chart {
			if days[d.Day] {
				t.Fatal("a day twice in the chart", got.Chart)
			}
			days[d.Day] = true
		}
		_, total, err := r.rep.Runs.Stays(r.ctx, r.run(sub).ID, runreport.Visible{}, 0, 50, 0)
		r.must(err)
		if total != 2 {
			t.Fatal(sub, total)
		}
	}
}

func TestAViewersLimitEndsTheAdOnce(t *testing.T) {
	r := setup(t)
	a := r.ad()
	r.must(r.s.Pool().QueryRow(r.ctx, "update ads set stop_after_views = 2 where id = $1 returning id", a.ID).Scan(new(int)))
	var bot string
	r.must(r.s.Pool().QueryRow(r.ctx, "select bot from bot_nums where num = 1").Scan(&bot))
	sight := func(user int64) {
		r.must(r.rep.Sighted(r.ctx, bot, []promoplan.Seen{{Button: int64(a.ID), User: user, At: r.now.UnixMilli()}}))
	}
	sight(5)
	sight(5)
	if ended, err := r.s.EndIfViewsReached(r.ctx, a.ID); err != nil || ended {
		t.Fatal(ended, err)
	}
	sight(6)
	first, err := r.s.EndIfViewsReached(r.ctx, a.ID)
	r.must(err)
	again, err := r.s.EndIfViewsReached(r.ctx, a.ID)
	r.must(err)
	got, err := r.s.Ad(r.ctx, a.ID)
	r.must(err)
	if !first || again || got.State != ads.Ended || got.EndedReason != ads.EndViews {
		t.Fatal(first, again, got.State, got.EndedReason)
	}
	r.must(r.rep.Sync(r.ctx))
	if run := r.run("ad:" + itoa(a.ID)); run.EndReason != runreport.EndViewers {
		t.Fatal(run.EndReason)
	}
}
