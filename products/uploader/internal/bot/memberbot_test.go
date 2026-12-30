package bot_test

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	linkv1 "github.com/mrjvadi/platform-contracts/link/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/kit/forcejoin"
	"github.com/mrjvadi/products/kit/memberlink"
	"github.com/mrjvadi/products/kit/memberlink/memberlinktest"
	"github.com/mrjvadi/products/uploader/internal/bot"
)

// ── the renter's paired ممبر bot ───────────────────────────────────────────

const memberChat = int64(-100)

// withMember pairs a fake ممبر that covers memberChat (where the bot itself is
// no administrator, so only the ممبر can check it) and rebuilds the bot to ask
// it, with tgv as its Telegram.
func (r *rig) withMember(t *testing.T, tgv bot.Telegram) (*memberlinktest.World, *memberlink.Hub) {
	t.Helper()
	r.tg.demoted[memberChat] = true
	w := memberlinktest.NewWorld(t, memberlinktest.NATS(t), "uploader")
	w.Member.SetChannels(linkv1.Channel{ChatID: memberChat, Title: "News", OK: true})
	hub := memberlink.New(memberlink.Config{Pairs: w.Consumer, Caller: w.Client, Own: r.tg, SelfID: botSelf, Log: memberlinktest.Quiet()})
	if err := hub.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(hub.Channels(t.Context()).Channels) != 1 { // loads the coverage
		t.Fatal("the member bot's channels were not loaded")
	}
	r.rebuild(t, tgv, hub)
	return w, hub
}

func (r *rig) rebuild(t *testing.T, tgv bot.Telegram, m bot.Members) {
	t.Helper()
	b, err := bot.New(tgv, r.st, r.sp, r.mem, bot.Config{BotID: botSelf, TokenFingerprint: fp, Reporter: r.reports, Instance: "inst_bot", Members: m},
		func() time.Time { return *r.nowRef }, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	r.bot = b
}

// locked makes code abc, locked to memberChat.
func (r *rig) locked(t *testing.T) {
	t.Helper()
	r.build(t, "abc")
	r.say(owner, "/setlock -100 https://t.me/news News")
	r.say(owner, "/lock abc -100")
	if c := r.code(t, "abc"); len(c.Gates.RequireMembership) != 1 {
		t.Fatalf("the lock was not saved: %s", r.allText())
	}
	r.tg.reset()
}

func (r *rig) delivered() bool { return len(r.tg.files()) == 1 }

func TestAMemberAnswerIsUsedForACodeLock(t *testing.T) {
	r := setup(t)
	w, _ := r.withMember(t, r.tg)
	r.locked(t)

	w.Member.Answer(memberChat, user, linkv1.StateMember, true) // Telegram, asked directly, would say "left"
	r.say(user, "abc")
	if !r.delivered() {
		t.Fatalf("the ممبر said member, got %+v", r.tg.last())
	}
	if w.Member.Asked() == 0 {
		t.Fatal("the ممبر was never asked")
	}
}

func TestAMemberAnswerIsUsedForALibraryLock(t *testing.T) {
	r := setup(t)
	w, _ := r.withMember(t, r.tg)
	r.build(t, "abc")
	l, err := r.st.UpsertLock(t.Context(), forcejoin.Lock{Kind: forcejoin.KindChat, Mode: forcejoin.Mandatory, ChatID: memberChat, Title: "News", CreatedBy: owner})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.st.DeleteLock(context.Background(), l.ID) })

	w.Member.Answer(memberChat, user, linkv1.StateAbsent, false)
	r.say(user, "abc")
	if r.delivered() {
		t.Fatal("the ممبر said absent, nothing may be sent")
	}
	w.Member.Answer(memberChat, user, linkv1.StateMember, true)
	r.say(user, "abc")
	if !r.delivered() {
		t.Fatalf("the ممبر said member, got %+v", r.tg.last())
	}
}

func TestAJoinRequestPassesOnlyWhenTheMemberSaysPass(t *testing.T) {
	r := setup(t)
	w, _ := r.withMember(t, r.tg)
	r.locked(t)

	w.Member.Answer(memberChat, user, linkv1.StateRequested, false)
	r.say(user, "abc")
	if r.delivered() {
		t.Fatal("a request the channel does not accept is not a membership")
	}
	w.Member.Answer(memberChat, user, linkv1.StateRequested, true)
	r.say(user, "abc")
	if !r.delivered() {
		t.Fatalf("a request the channel accepts passes, got %+v", r.tg.last())
	}
}

func TestADeadMemberFallsBackToTheBotsOwnCheck(t *testing.T) {
	r := setup(t)
	w, _ := r.withMember(t, r.tg)
	r.locked(t)

	w.Member.Stop()
	r.tg.members[memberChat] = map[int64]string{user: "member"}
	r.say(user, "abc")
	if !r.delivered() {
		t.Fatalf("with the ممبر gone the bot's own check decides, got %+v", r.tg.last())
	}
}

func TestWhenNobodyCanAnswerNobodyPasses(t *testing.T) {
	r := setup(t)
	w, _ := r.withMember(t, r.tg)
	r.locked(t)

	w.Member.Stop()
	r.tg.blind[memberChat] = true
	r.tg.members[memberChat] = map[int64]string{user: "member"}
	r.say(user, "abc")
	if r.delivered() || r.tg.last().kb != nil || !strings.Contains(r.tg.last().text, "دوباره") {
		t.Fatalf("expected the honest try-again line, got %+v", r.tg.last())
	}
}

// goneTG says every user is a restricted account that has left the chat.
type goneTG struct{ *fakeTG }

func (g goneTG) GetChatMember(ctx context.Context, chat, who int64) (tg.ChatMember, error) {
	if who == botSelf {
		return g.fakeTG.GetChatMember(ctx, chat, who)
	}
	left := false
	return tg.ChatMember{Status: "restricted", IsMember: &left}, nil
}

func TestARestrictedUserWhoLeftIsOut(t *testing.T) {
	r := setup(t)
	r.locked(t)
	r.rebuild(t, goneTG{r.tg}, nil)

	r.say(user, "abc")
	if r.delivered() {
		t.Fatal("restricted and gone is not a member")
	}
}

func TestALockOnAChatNobodyCanCheckIsRefused(t *testing.T) {
	r := setup(t)
	w, _ := r.withMember(t, r.tg)
	_ = w
	r.build(t, "abc")
	other := int64(-555)
	r.tg.demoted[other] = true // the bot is no administrator there and the ممبر does not cover it

	r.say(owner, "/lock abc -555")
	if !strings.Contains(r.tg.last().text, "ربات ممبر شما می‌بیند") {
		t.Fatalf("expected the reason, got %q", r.tg.last().text)
	}
	if c := r.code(t, "abc"); len(c.Gates.RequireMembership) != 0 {
		t.Fatalf("the lock was saved: %v", c.Gates.RequireMembership)
	}
}

func TestASavedLockStillWorksAfterTheMemberIsDisconnected(t *testing.T) {
	r := setup(t)
	w, hub := r.withMember(t, r.tg)
	r.locked(t) // saved only because the ممبر covers the chat

	if err := hub.Watch(w.Consumer).Delete(t.Context(), w.Member.Self.Address); err != nil {
		t.Fatal(err)
	}
	if err := hub.Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.tg.members[memberChat] = map[int64]string{user: "member"}
	r.say(user, "abc")
	if !r.delivered() {
		t.Fatalf("the saved lock must keep working on the bot's own check, got %+v", r.tg.last())
	}
}

func TestWithoutABusTheBotChecksAloneAsBefore(t *testing.T) {
	r := setup(t) // no Members given: the bot's own view only
	r.locked(t)

	r.say(user, "abc")
	if r.delivered() {
		t.Fatal("not a member yet")
	}
	r.tg.members[memberChat] = map[int64]string{user: "member"}
	r.say(user, "abc")
	if !r.delivered() {
		t.Fatalf("a member passes, got %+v", r.tg.last())
	}
}
