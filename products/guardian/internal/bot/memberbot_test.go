package bot_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/guardian/internal/bot"
	"github.com/mrjvadi/products/guardian/internal/store"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/memberlink/memberlinktest"
)

// ── the owner's paired ممبر bot ────────────────────────────────────────────

const (
	memberChat = int64(-1001)
	guardianID = int64(555)
)

// rebuild replaces the bot with one that asks m and sees Telegram through tgv.
func (r *rig) rebuild(tgv bot.Telegram, m bot.Members) {
	r.t.Helper()
	b, err := bot.New(tgv, r.st, bot.Config{Username: "my_guard_bot", Box: r.box, Limiter: &bot.MemoryLimiter{}, Words: r.words, Members: m, BotID: guardianID},
		func() time.Time { return r.now }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		r.t.Fatal(err)
	}
	r.bot = b
}

// withMember pairs a fake ممبر that covers memberChat and makes the bot ask it.
func (r *rig) withMember() *memberlinktest.World {
	r.t.Helper()
	w := memberlinktest.NewWorld(r.t, memberlinktest.NATS(r.t), "guardian")
	w.Member.SetChannels(linkv1.Channel{ChatID: memberChat, Title: "Main", OK: true})
	hub := memberlink.New(memberlink.Config{Pairs: w.Consumer, Caller: w.Client, Own: r.tg, SelfID: guardianID, Log: memberlinktest.Quiet()})
	if err := hub.Sync(r.t.Context()); err != nil {
		r.t.Fatal(err)
	}
	if len(hub.Channels(r.t.Context()).Channels) != 1 { // loads the coverage
		r.t.Fatal("the member bot's channels were not loaded")
	}
	r.rebuild(r.tg, hub)
	return w
}

func (r *rig) passed() bool { return r.counter(store.KindSent) == 1 }

func TestAMemberAnswerIsUsedForALock(t *testing.T) {
	r := setup(t)
	r.lock(memberChat, "Main", "https://t.me/main")
	w := r.withMember()

	w.Member.Answer(memberChat, alice, linkv1.StateMember, true) // Telegram alone would say "left"
	r.start(alice, r.code.Code)
	if !r.passed() || w.Member.Asked() == 0 {
		t.Fatalf("the ممبر said member, got %+v", r.tg.last())
	}
}

func TestAJoinRequestPassesOnlyWhenTheMemberSaysPass(t *testing.T) {
	r := setup(t)
	r.lock(memberChat, "Main", "https://t.me/main")
	w := r.withMember()

	w.Member.Answer(memberChat, alice, linkv1.StateRequested, false)
	r.start(alice, r.code.Code)
	if r.passed() || r.refusals(bot.ReasonJoin) != 1 {
		t.Fatal("a request the channel does not accept is not a membership")
	}
	w.Member.Answer(memberChat, alice, linkv1.StateRequested, true)
	r.start(alice, r.code.Code)
	if !r.passed() {
		t.Fatalf("a request the channel accepts passes, got %+v", r.tg.last())
	}
}

func TestADeadMemberFallsBackToTheBotsOwnCheck(t *testing.T) {
	r := setup(t)
	r.lock(memberChat, "Main", "https://t.me/main")
	w := r.withMember()

	w.Member.Stop()
	r.tg.members[[2]int64{memberChat, alice}] = "member"
	r.start(alice, r.code.Code)
	if !r.passed() {
		t.Fatalf("with the ممبر gone the bot's own check decides, got %+v", r.tg.last())
	}
}

func TestWhenNobodyCanAnswerNobodyPasses(t *testing.T) {
	r := setup(t)
	r.lock(memberChat, "Main", "https://t.me/main")
	w := r.withMember()

	w.Member.Stop()
	r.tg.failing[memberChat] = true
	r.tg.members[[2]int64{memberChat, alice}] = "member"
	r.start(alice, r.code.Code)
	if r.passed() || r.refusals(bot.ReasonUnverifiable) != 1 {
		t.Fatalf("expected the honest unverifiable answer, got %+v", r.tg.last())
	}
}

// goneTG says every user is a restricted account that has left the chat.
type goneTG struct{ *fakeTG }

func (g goneTG) GetChatMember(ctx context.Context, chat, who int64) (tg.ChatMember, error) {
	left := false
	return tg.ChatMember{Status: "restricted", IsMember: &left}, nil
}

func TestARestrictedUserWhoLeftIsOut(t *testing.T) {
	r := setup(t)
	r.lock(memberChat, "Main", "https://t.me/main")
	r.rebuild(goneTG{r.tg}, nil)

	r.start(alice, r.code.Code)
	if r.passed() || r.refusals(bot.ReasonJoin) != 1 {
		t.Fatal("restricted and gone is not a member")
	}
}
