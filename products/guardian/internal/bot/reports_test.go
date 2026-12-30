package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/runreport"
)

// inviting adds the call the report's admin check needs; it is never made here.
type inviting struct{ *fakeTG }

func (inviting) CreateChatInviteLink(context.Context, int64, tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	return tg.ChatInviteLink{}, nil
}

func reporting(t *testing.T) (*rig, *forcejoin.Reports) {
	t.Helper()
	r := setup(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	members := memberlink.New(memberlink.Config{Own: r.tg, SelfID: 999, Log: log})
	x := forcejoin.NewReports(r.st.Pool(), r.st.LockRepo(), forcejoin.Verifier{API: inviting{r.tg}, BotID: 999}, members, log)
	b, err := bot.New(r.tg, r.st, bot.Config{Username: "my_guard_bot", Box: r.box, Limiter: &bot.MemoryLimiter{}, Words: r.words, Reports: x},
		func() time.Time { return r.now }, log)
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { x.Recorder.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return r, x
}

func (r *rig) member(chat, user int64, was, is string, by int64) {
	update := &tg.ChatMemberUpdated{Chat: tg.Chat{ID: chat, Type: "channel"}, From: tg.User{ID: by}, Date: time.Now().Unix(),
		OldChatMember: tg.ChatMember{User: tg.User{ID: user}, Status: was}, NewChatMember: tg.ChatMember{User: tg.User{ID: user}, Status: is}}
	if user == 999 {
		r.bot.Handle(context.Background(), tg.Update{MyChatMember: update})
		return
	}
	r.bot.Handle(context.Background(), tg.Update{ChatMember: update})
}

func (r *rig) told(part string) int {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	n := 0
	for _, o := range r.tg.out {
		if o.chat == owner && strings.Contains(o.text, part) {
			n++
		}
	}
	return n
}

func TestALocksReportCountsJoinsLeavesAndOutages(t *testing.T) {
	ctx := context.Background()
	r, x := reporting(t)
	l := r.lock(-1001, "Chan", "https://t.me/chan")
	if err := x.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	run, err := x.Runs.Live(ctx, forcejoin.Subject(l.ID))
	if err != nil {
		t.Fatal(err)
	}
	r.start(alice, r.code.Code) // sees the wall
	r.tg.members[[2]int64{-1001, alice}] = "member"
	r.press(alice, "ck:"+r.code.Code)
	x.Recorder.Flush(ctx)
	report := func() runreport.Report {
		out, err := x.Runs.Report(ctx, run.ID, runreport.VisibleFrom(nil), runreport.Metrics{})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := report(); *got.Viewers != 1 || *got.Joined != 1 || *got.StillIn != 1 {
		t.Fatal(*got.Viewers, *got.Joined, *got.StillIn)
	}
	r.member(-1001, alice, "member", "left", alice)
	x.Recorder.Flush(ctx)
	if got := report(); *got.Left != 1 {
		t.Fatal(*got.Left)
	}
	r.member(-1001, 999, "administrator", "kicked", 55)
	r.member(-1001, 999, "kicked", "left", 55)
	if r.told("خارج شده") != 1 || report().Outage == nil || report().Outage.ByUser != 55 {
		t.Fatal(r.told("خارج شده"), report().Outage)
	}
	r.member(-1001, 999, "left", "administrator", 55)
	x.Tick(ctx)
	x.Tick(ctx)
	if report().Outage != nil {
		t.Fatal("the re-check did not finish", report().Outage)
	}

	// the owner asks by id; others only once it is shared
	r.say(owner, "/report "+run.ID)
	if !strings.Contains(r.tg.last().text, run.ID) {
		t.Fatal(r.tg.last().text)
	}
	r.start(alice, "r_"+run.ID)
	if strings.Contains(r.tg.last().text, run.ID) {
		t.Fatal("an unshared report was shown")
	}
	if err := x.Runs.Share(ctx, run.ID, true); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Hour)
	r.start(alice, "r_"+run.ID)
	if got := r.tg.last().text; !strings.Contains(got, run.ID) || strings.Contains(got, "1001") {
		t.Fatal(got)
	}
}
