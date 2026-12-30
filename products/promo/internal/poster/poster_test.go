package poster_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/promo/internal/banner"
	"github.com/mrjvadi/products/promo/internal/jobs"
	"github.com/mrjvadi/products/promo/internal/store"
)

func (w *world) reservations() []jobs.OpenReservation {
	w.t.Helper()
	open, err := w.st.OpenReservations(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return open
}

func (w *world) state(id int64) string {
	w.t.Helper()
	r, err := w.st.Reservation(context.Background(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	return r.State
}

func (w *world) expectDisplay(label string, want ...int64) {
	w.t.Helper()
	if got := w.api.display(); !slices.Equal(got, want) {
		w.t.Fatalf("%s: on display %v, want %v", label, got, want)
	}
}

func TestRepliesFollowOneAnotherEachForItsOwnTimeAndTheCycleEndsWithTheLast(t *testing.T) {
	w := newWorld(t)
	b := w.banner("offer", nil, 5, 10)
	w.campaign(nil, b)
	w.advance(at(10, 0), 30*time.Second)
	w.expectDisplay("the main post comes at its slot", 1001)
	w.advance(at(10, 0).Add(30*time.Second), 30*time.Second)
	w.expectDisplay("the first reply sits under it", 1001, 1002)
	if got := w.api.copied[1].ReplyTo; got != 1001 {
		t.Fatal("a reply must reply to the main post, not to", got)
	}
	w.advance(at(10, 5).Add(30*time.Second), 30*time.Second)
	w.expectDisplay("the first reply gives way to the second", 1001, 1003)
	w.advance(at(10, 14), 30*time.Second)
	w.expectDisplay("the second is still up before its time is over", 1001, 1003)
	w.advance(at(10, 15), 30*time.Second)
	w.expectDisplay("the cycle ends with the last reply: everything goes")
	if got := w.state(1); got != jobs.Closed {
		t.Fatal("the cycle ran its course, it was not cut:", got)
	}
}

func TestTheEndOfTheWindowCutsTheRunningCycleAndDeletesWhatIsUp(t *testing.T) {
	w := newWorld(t)
	w.now = at(23, 0)
	b := w.banner("night", nil, 120, 120)
	w.campaign(func(c *banner.CampaignSpec) {
		c.Windows = []linkv1.Window{{Days: 0x7f, From: 22 * 60, To: 2 * 60}}
	}, b)
	w.advance(at(23, 0).Add(time.Minute), time.Minute)
	first := w.reservations()
	if len(first) == 0 {
		t.Fatal("nothing planned")
	}
	w.advance(at(25, 5), time.Minute) // 01:05 the next day
	w.expectDisplay("the second reply is up an hour before the window ends", 1001, 1003)
	w.advance(at(26, 1), time.Minute) // past 02:00
	w.expectDisplay("the window closed: nothing stays")
	if got := w.state(first[0].ID); got != jobs.CutShort {
		t.Fatal("the cycle was cut short, not finished:", got)
	}
	for _, r := range w.reservations() {
		if r.At.Before(at(26, 0)) || r.At.After(at(26, 0)) && r.At.Before(at(46, 0)) {
			t.Fatal("a send was planned outside the window:", r.At)
		}
	}
}

func TestPlanningAgainAndAgainPlansNothingTwice(t *testing.T) {
	w := newWorld(t)
	b := w.banner("x", nil, 5)
	w.campaign(nil, b)
	ctx := context.Background()
	_ = w.pl.Tick(ctx)
	first, _ := w.st.JobCounts(ctx)
	for i := 0; i < 5; i++ {
		_ = w.pl.Tick(ctx)
	}
	again, _ := w.st.JobCounts(ctx)
	if first["pending"] == 0 || first["pending"] != again["pending"] || len(w.reservations()) != 1 {
		t.Fatal(first, again)
	}
}

func TestTheReminderComesTheLeadBeforeTheSendAndOnlyOnce(t *testing.T) {
	w := newWorld(t)
	w.now = at(9, 30)
	b := w.banner("sale", nil)
	w.campaign(func(c *banner.CampaignSpec) {
		c.Windows = []linkv1.Window{{Days: 0x7f, From: 10 * 60, To: 12 * 60}}
	}, b)
	w.advance(at(9, 48), time.Minute)
	if len(w.out.got) != 0 {
		t.Fatal("reminded too early", w.out.got)
	}
	w.advance(at(9, 52), time.Minute)
	if len(w.out.got) != 1 || !strings.Contains(w.out.got[0], "sale") || !strings.Contains(w.out.got[0], "10:00") {
		t.Fatal(w.out.got)
	}
	w.advance(at(10, 5), time.Minute)
	if len(w.out.got) != 1 {
		t.Fatal("reminded twice", w.out.got)
	}
	w.expectDisplay("and the banner went up at its time", 1001)
}

func TestABannerThatStaysLastIsRepostedUnderSomeoneElsesPost(t *testing.T) {
	w := newWorld(t)
	b := w.banner("keep", func(s *banner.Spec) { s.KeepAsLast, s.Pin, s.DeletePrevious = true, true, true })
	w.campaign(func(c *banner.CampaignSpec) { c.IntervalMinutes = 600 }, b)
	w.advance(at(10, 0), 30*time.Second)
	w.expectDisplay("posted", 1001)
	if !slices.Equal(w.api.pins, []int64{1001}) {
		t.Fatal("the banner asked to be pinned", w.api.pins)
	}
	ctx := context.Background()
	post := tg.Message{MessageID: w.api.external(), Chat: tg.Chat{ID: chat, Type: "channel"}}
	w.post.OnChannelPost(ctx, post)
	w.post.OnChannelPost(ctx, post) // Telegram delivers an update twice
	w.advance(at(10, 2), 30*time.Second)
	w.expectDisplay("reposted once, the old copy deleted", 1003)
	if !slices.Equal(w.api.pins, []int64{1001, 1003}) {
		t.Fatal("the new copy is pinned", w.api.pins)
	}
	w.post.OnChannelPost(ctx, tg.Message{MessageID: 1003, Chat: post.Chat}) // its own copy
	w.post.OnChannelPost(ctx, tg.Message{MessageID: 5, Chat: post.Chat})    // older than what it shows
	w.advance(at(10, 4), 30*time.Second)
	w.expectDisplay("its own and older posts change nothing", 1003)
	w.post.OnChannelPost(ctx, tg.Message{MessageID: w.api.external(), Chat: post.Chat})
	w.advance(at(10, 6), 30*time.Second)
	w.expectDisplay("a later post pushes it down again", 1005)
}

func TestABannerThatDoesNotStayLastPushesOneThatDoesBackToTheBottom(t *testing.T) {
	w := newWorld(t)
	keep := w.banner("keep", func(s *banner.Spec) { s.KeepAsLast, s.DeletePrevious = true, true })
	plain := w.banner("plain", nil)
	w.campaign(func(c *banner.CampaignSpec) { c.IntervalMinutes = 600 }, keep)
	w.campaign(func(c *banner.CampaignSpec) { c.IntervalMinutes = 600 }, plain)
	w.advance(at(10, 2), 30*time.Second)
	got := w.api.display()
	if len(got) != 2 || got[0] != 1002 || got[1] != 1003 {
		t.Fatal("the keep-last copy must be the newest message:", got)
	}
}

func TestTwoBannersThatBothStayLastDoNotRepostEachOtherForever(t *testing.T) {
	w := newWorld(t)
	a := w.banner("a", func(s *banner.Spec) { s.KeepAsLast, s.DeletePrevious = true, true })
	b := w.banner("b", func(s *banner.Spec) { s.KeepAsLast, s.DeletePrevious = true, true })
	w.campaign(func(c *banner.CampaignSpec) { c.IntervalMinutes = 600 }, a)
	w.campaign(func(c *banner.CampaignSpec) { c.IntervalMinutes = 600 }, b)
	w.advance(at(10, 30), 30*time.Second)
	if n := w.api.calls["copy"]; n != 2 {
		t.Fatal("two sends and nothing else expected, got", n, "copies")
	}
}

func TestTheChannelsButtonsGoUnderPostsThatHaveNone(t *testing.T) {
	w := newWorld(t)
	ctx := context.Background()
	rows := [][]banner.Button{{{Text: "Join", URL: "https://t.me/x"}}}
	if err := w.st.SetPostButtons(ctx, chat, store.PostButtons{Enabled: true, Rows: rows}); err != nil {
		t.Fatal(err)
	}
	ch := tg.Chat{ID: chat, Type: "channel"}
	w.post.OnChannelPost(ctx, tg.Message{MessageID: 2000, Chat: ch})
	w.post.OnChannelPost(ctx, tg.Message{MessageID: 2001, Chat: ch, ReplyMarkup: &tg.InlineKeyboardMarkup{
		InlineKeyboard: [][]tg.InlineKeyboardButton{{{Text: "mine", URL: "https://a.b"}}}}})
	w.advance(at(10, 1), 30*time.Second)
	kb := w.api.edits[2000]
	if kb == nil || kb.InlineKeyboard[0][0].URL != "https://t.me/x" {
		t.Fatal("the post got no buttons:", w.api.edits)
	}
	if _, touched := w.api.edits[2001]; touched {
		t.Fatal("a post that had its own buttons was changed")
	}
	_ = w.st.SetPostButtons(ctx, chat, store.PostButtons{Enabled: false, Rows: rows})
	w.post.OnChannelPost(ctx, tg.Message{MessageID: 2002, Chat: ch})
	w.advance(at(10, 3), 30*time.Second)
	if _, touched := w.api.edits[2002]; touched {
		t.Fatal("buttons were added although they are switched off")
	}
}

func TestA429WaitsRetryAfterAndThenPostsWithoutBurningAnAttempt(t *testing.T) {
	w := newWorld(t)
	w.api.fail["copy"] = []error{&tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: 30 * time.Second}}
	w.campaign(nil, w.banner("x", nil))
	w.advance(at(10, 0).Add(20*time.Second), 5*time.Second)
	w.expectDisplay("still waiting")
	w.advance(at(10, 1).Add(5*time.Second), 5*time.Second)
	w.expectDisplay("posted after the wait", 1001)
	if w.api.calls["copy"] != 2 {
		t.Fatal(w.api.calls)
	}
}

func TestA403LosesTheChannelStopsItsJobsAndLeavesTheOthersAlone(t *testing.T) {
	w := newWorld(t)
	w.api.fail["copy"] = []error{apiErr(403, "Forbidden: bot was kicked from the channel chat")}
	w.campaign(nil, w.banner("x", nil))
	w.advance(at(10, 30), time.Minute)
	if len(w.hl.lost) != 1 || w.hl.lost[0] != chat {
		t.Fatal("the channel was not reported lost", w.hl.lost)
	}
	w.expectDisplay("nothing is posted into a lost channel")
	if len(w.reservations()) != 0 {
		t.Fatal("work was planned for a lost channel", w.reservations())
	}
	if w.api.calls["copy"] != 1 {
		t.Fatal("the bot kept trying:", w.api.calls)
	}
}

func TestAMissingRightOn400IsALossToo(t *testing.T) {
	w := newWorld(t)
	w.api.fail["copy"] = []error{apiErr(400, "Bad Request: not enough rights to send text messages to the chat")}
	w.campaign(nil, w.banner("x", nil))
	w.advance(at(10, 1), time.Minute)
	if len(w.hl.lost) != 1 {
		t.Fatal(w.hl.lost)
	}
}

func TestADeleteOfAMessageAlreadyGoneIsDone(t *testing.T) {
	w := newWorld(t)
	b := w.banner("x", func(s *banner.Spec) { s.Pin = false }, 5)
	w.campaign(nil, b)
	w.advance(at(10, 1), 30*time.Second)
	w.api.fail["delete"] = []error{apiErr(400, "Bad Request: message to delete not found"), apiErr(400, "Bad Request: message to delete not found")}
	w.advance(at(10, 6), 30*time.Second)
	counts, _ := w.st.JobCounts(context.Background())
	if counts["failed"] != 0 || counts["running"] != 0 {
		t.Fatal("a message the admin deleted by hand failed the job:", counts)
	}
}

func TestASourceMessageThatIsGoneFailsTheSendOnceAndTellsTheAdmins(t *testing.T) {
	w := newWorld(t)
	w.api.fail["copy"] = []error{apiErr(400, "Bad Request: message to copy not found")}
	w.campaign(nil, w.banner("gone", nil))
	w.advance(at(10, 5), time.Minute)
	if w.api.calls["copy"] != 1 {
		t.Fatal("a permanent failure was retried", w.api.calls)
	}
	told := 0
	for _, n := range w.out.got {
		if strings.Contains(n, "gone") && strings.Contains(n, "ارسال نشد") {
			told++
		}
	}
	if told != 1 {
		t.Fatal(w.out.got)
	}
}

func TestPausingCancelsWhatIsPlannedAndEndingCutsWhatIsUp(t *testing.T) {
	w := newWorld(t)
	w.now = at(9, 50)
	b := w.banner("x", nil, 30)
	c := w.campaign(func(sp *banner.CampaignSpec) {
		sp.Windows = []linkv1.Window{{Days: 0x7f, From: 10 * 60, To: 12 * 60}}
	}, b)
	_ = w.pl.Tick(context.Background())
	if len(w.reservations()) != 1 {
		t.Fatal("the 10:00 send should be planned by now")
	}
	c, err := w.st.ChangeCampaignState(context.Background(), c.ID, c.Version, banner.Pause)
	if err != nil {
		t.Fatal(err)
	}
	w.advance(at(10, 10), time.Minute)
	w.expectDisplay("a paused campaign posts nothing")
	c, _ = w.st.ChangeCampaignState(context.Background(), c.ID, c.Version, banner.Resume)
	w.advance(at(10, 12), time.Minute)
	w.expectDisplay("resumed: the next slot posts", 1001, 1002)
	if _, err := w.st.ChangeCampaignState(context.Background(), c.ID, c.Version, banner.End); err != nil {
		t.Fatal(err)
	}
	w.advance(at(10, 14), time.Minute)
	w.expectDisplay("ended: what was up is cut at once")
}

func TestTwoWorkersPostABannerOnce(t *testing.T) {
	w := newWorld(t)
	w.campaign(nil, w.banner("x", nil, 5))
	if err := w.pl.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 1; n > 0; {
				n, _ = w.ex.Tick(context.Background())
			}
		}()
	}
	wg.Wait()
	if w.api.calls["copy"] != 1 {
		t.Fatal("the main post was copied", w.api.calls["copy"], "times")
	}
}

func (w *world) uncertainNotices() int {
	n := 0
	for _, s := range w.out.got {
		if strings.Contains(s, "معلوم نیست") {
			n++
		}
	}
	return n
}

func TestACrashAfterThePostBeforeItWasNotedNeverPostsAgainAndTellsTheAdminsOnce(t *testing.T) {
	w := newWorld(t)
	w.campaign(nil, w.banner("offer", nil, 5))
	_ = w.pl.Tick(context.Background())
	ctx, kill := context.WithCancel(context.Background())
	w.api.afterCopy = kill // the process dies right after Telegram said yes
	_, _ = w.ex.Tick(ctx)
	w.api.afterCopy = nil
	if w.api.calls["copy"] != 1 {
		t.Fatal("the crash did not happen where intended:", w.api.calls)
	}
	w.now = w.now.Add(5 * time.Minute) // the lease ran out: the job is claimed again
	w.advance(w.now.Add(10*time.Minute), 30*time.Second)
	if w.api.calls["copy"] != 1 {
		t.Fatal("the banner was posted a second time:", w.api.calls["copy"])
	}
	if got := w.uncertainNotices(); got != 1 {
		t.Fatal("the admins must be told exactly once, were told", got, w.out.got)
	}
	if w.state(1) != jobs.Failed {
		t.Fatal("the send should be given up, not left half done:", w.state(1))
	}
}

func TestAFailedSendThatPostedNothingIsRetriedAndNotCalledUncertain(t *testing.T) {
	w := newWorld(t)
	w.api.fail["copy"] = []error{apiErr(502, "Bad Gateway")}
	w.campaign(nil, w.banner("offer", nil))
	w.advance(at(10, 3), 30*time.Second)
	w.expectDisplay("the retry posted it once", 1001)
	if w.api.calls["copy"] != 2 || w.uncertainNotices() != 0 {
		t.Fatal(w.api.calls, w.out.got)
	}
}

func TestADeleteThatFailsIsRetriedUntilTheCycleIsClosed(t *testing.T) {
	w := newWorld(t)
	w.campaign(nil, w.banner("offer", nil, 5))
	w.advance(at(10, 2), 30*time.Second)
	w.api.fail["delete"] = []error{apiErr(502, "Bad Gateway")}
	w.advance(at(10, 12), 30*time.Second)
	w.expectDisplay("everything deleted after the retry")
	if w.api.calls["delete"] < 3 {
		t.Fatal("the delete was not retried", w.api.calls)
	}
}
