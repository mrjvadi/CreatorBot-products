package bot_test

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/mrjvadi/platform-sdk-go/tg"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/membership"
	"github.com/mrjvadi/products/kit/runreport"
	"github.com/mrjvadi/products/uploader/internal/bot"
)

type linkingTG struct{ *lockTG }

func (linkingTG) CreateChatInviteLink(context.Context, int64, tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	return tg.ChatInviteLink{InviteLink: "https://t.me/+x"}, nil
}

// unknownMembers answers no membership check.
type unknownMembers struct{}

func (unknownMembers) Check(context.Context, int64, int64) membership.Result {
	return membership.Result{}
}

// setupReports is setupLocks with the lock reports wired, one channel locked
// and a code to take.
func setupReports(t *testing.T) (*rig, *forcejoin.Reports, forcejoin.Lock) {
	t.Helper()
	r, lt := setupLocks(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	x := r.st.NewLockReports(forcejoin.Verifier{API: linkingTG{lt}, BotID: botID}, unknownMembers{}, log)
	b, err := bot.New(lt, r.st, r.sp, r.mem, bot.Config{BotID: botID, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot",
		Reports: x}, time.Now, log)
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { x.Recorder.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	r.build(t, "abc")
	r.say(owner, "/gl add @mychannel")
	locks, err := r.st.LockLibrary(context.Background())
	if err != nil || len(locks) != 1 {
		t.Fatal(locks, err)
	}
	r.tg.reset()
	return r, x, locks[0]
}

func liveRun(t *testing.T, x *forcejoin.Reports, l forcejoin.Lock) runreport.Run {
	t.Helper()
	x.Recorder.Flush(context.Background())
	got, _, err := x.Runs.List(context.Background(), forcejoin.Subject(l.ID), 1, 0)
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	return got[0]
}

func TestAReportCountsWhoSawTheLockAndWhoJoined(t *testing.T) {
	r, x, l := setupReports(t)
	r.say(user, "abc")
	if run := liveRun(t, x, l); run.Viewers != 1 || run.Members != 0 {
		t.Fatalf("shown: %+v", run)
	}
	r.tg.members[-100][user] = "member"
	r.chatMember(tg.Chat{ID: -100, Type: "channel"}, user, "left", "member")
	run := liveRun(t, x, l)
	if run.Members != 1 {
		t.Fatalf("joined: %+v", run)
	}
	r.tg.reset()
	r.press(owner, "gl:rp:"+itoa(l.ID))
	if !strings.Contains(r.tg.last().text, run.ID) {
		t.Fatalf("report screen: %q", r.tg.last().text)
	}
}

func TestASharedReportLinkOpensOnlyWhenShared(t *testing.T) {
	r, x, l := setupReports(t)
	run := liveRun(t, x, l)
	link := "/start " + runreport.SharePrefix + run.ID
	r.say(user, link)
	if strings.Contains(r.tg.last().text, run.ID) {
		t.Fatalf("a stranger reads an unshared report: %q", r.tg.last().text)
	}
	if err := x.Runs.Share(context.Background(), run.ID, true); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.say(user, link)
	if !strings.Contains(r.tg.last().text, run.ID) {
		t.Fatalf("shared report: %q", r.tg.last().text)
	}
}

func TestAWaitingLockAsksNobodyUntilItStarts(t *testing.T) {
	r, x, l := setupReports(t)
	later := time.Now().Add(time.Hour)
	if _, err := x.Runs.SetLimits(context.Background(), forcejoin.Subject(l.ID), runreport.Limits{StartAt: &later}); err != nil {
		t.Fatal(err)
	}
	r.say(user, "abc")
	if len(r.tg.files()) != 1 {
		t.Fatalf("a lock that has not started held the user: %q", r.tg.last().text)
	}
}

func TestAFullLockSwitchesOffAndTellsTheAdmins(t *testing.T) {
	r, x, l := setupReports(t)
	if _, err := x.Runs.SetLimits(context.Background(), forcejoin.Subject(l.ID), runreport.Limits{MaxViewers: 1}); err != nil {
		t.Fatal(err)
	}
	r.tg.reset()
	r.say(user, "abc")
	run := liveRun(t, x, l)
	got, err := r.st.Lock(context.Background(), l.ID)
	if err != nil || got.Active || run.EndReason != runreport.EndViewers {
		t.Fatal(got.Active, run.EndReason, err)
	}
	if told := r.sentTo(owner); len(told) != 1 || !strings.Contains(told[0].text, run.ID) {
		t.Fatalf("notice %+v", told)
	}
}

// loseAdmin is the update Telegram sends when the bot stops being an admin of
// the locked channel.
func loseAdmin(r *rig) {
	r.tg.members[-100][botID] = "member"
	r.bot.Handle(context.Background(), tg.Update{MyChatMember: &tg.ChatMemberUpdated{
		Chat:          tg.Chat{ID: -100, Type: "channel", Title: "My Channel"},
		OldChatMember: tg.ChatMember{Status: "administrator"}, NewChatMember: tg.ChatMember{Status: "member"},
	}})
}

func TestLosingTheChatIsRecordedOnceAndOneNoticeGoes(t *testing.T) {
	r, x, l := setupReports(t)
	loseAdmin(r)
	loseAdmin(r)
	run := liveRun(t, x, l)
	gaps, err := x.Runs.Gaps(context.Background(), run.ID)
	if err != nil || len(gaps) != 1 {
		t.Fatal(gaps, err)
	}
	if told := r.sentTo(owner); len(told) != 1 || !strings.Contains(told[0].text, run.ID) {
		t.Fatalf("notice %+v", told)
	}
}

// warnedOfTheLoss checks that the plain warning went, once.
func warnedOfTheLoss(t *testing.T, r *rig) {
	t.Helper()
	if told := r.sentTo(owner); len(told) != 1 || !strings.Contains(told[0].text, "دیگر ادمین نیست") {
		t.Fatalf("warning %+v", told)
	}
}

func TestALockWithNoLiveReportStillWarnsWhenTheChatIsLost(t *testing.T) {
	r, x, l := setupReports(t)
	if err := x.Runs.End(context.Background(), forcejoin.Subject(l.ID), runreport.EndManual); err != nil {
		t.Fatal(err)
	}
	loseAdmin(r)
	warnedOfTheLoss(t, r)
}

func TestAnOutageThatCannotBeWrittenStillWarns(t *testing.T) {
	r, _, _ := setupReports(t)
	asOwner := func(sql string) {
		t.Helper()
		conn, err := pgx.Connect(context.Background(), os.Getenv("UPLOADER_TEST_OWNER_DSN"))
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close(context.Background())
		if _, err := conn.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	asOwner("revoke insert on report_gaps from uploader_app")
	t.Cleanup(func() { asOwner("grant insert on report_gaps to uploader_app") })
	loseAdmin(r)
	warnedOfTheLoss(t, r)
}
