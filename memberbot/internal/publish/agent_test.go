package publish

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	memberv1 "github.com/mrjvadi/platform-contracts/member/v1"
	publisherv1 "github.com/mrjvadi/platform-contracts/publisher/v1"
	sponsorv1 "github.com/mrjvadi/platform-contracts/sponsor/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

type sent struct {
	chat    int64
	kind    string // photo or text
	text    string
	file    string
	opts    tg.SendOpts
	message int64
}

type fakeTG struct {
	mu         sync.Mutex
	count      int
	countErr   []error // consumed one per call
	sends      []sent
	sendErr    error
	nextMsg    int64
	deleted    []int64
	deleteErr  error
	links      []tg.InviteLinkOpts
	revoked    []string
	revokeErr  error
	toasts     []string
	stripped   []int64
	approved   []int64
	approveErr error
	declined   []int64
}

func (f *fakeTG) GetChatMemberCount(context.Context, int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.countErr) > 0 {
		e := f.countErr[0]
		f.countErr = f.countErr[1:]
		if e != nil {
			return 0, e
		}
	}
	return f.count, nil
}

func (f *fakeTG) record(s sent) (tg.Message, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return tg.Message{}, f.sendErr
	}
	f.nextMsg++
	s.message = 100 + f.nextMsg
	f.sends = append(f.sends, s)
	return tg.Message{MessageID: s.message}, nil
}

func (f *fakeTG) SendFileOpts(_ context.Context, chat int64, _, file, caption string, o tg.SendOpts) (tg.Message, error) {
	return f.record(sent{chat: chat, kind: "photo", file: file, text: caption, opts: o})
}

func (f *fakeTG) SendMessageOpts(_ context.Context, chat int64, text string, o tg.SendOpts) (tg.Message, error) {
	return f.record(sent{chat: chat, kind: "text", text: text, opts: o})
}

func (f *fakeTG) DeleteMessage(_ context.Context, _, id int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, id)
	return f.deleteErr
}

func (f *fakeTG) CreateChatInviteLink(_ context.Context, _ int64, o tg.InviteLinkOpts) (tg.ChatInviteLink, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.links = append(f.links, o)
	return tg.ChatInviteLink{InviteLink: "https://t.me/+abc", Name: o.Name}, nil
}

func (f *fakeTG) RevokeChatInviteLink(_ context.Context, _ int64, l string) (tg.ChatInviteLink, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.revoked = append(f.revoked, l)
	return tg.ChatInviteLink{InviteLink: l}, f.revokeErr
}

func (f *fakeTG) AnswerCallbackQuery(_ context.Context, _, text string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.toasts = append(f.toasts, text)
	return nil
}

func (f *fakeTG) EditMessageReplyMarkup(_ context.Context, _, id int64, kb *tg.InlineKeyboardMarkup) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if kb == nil {
		f.stripped = append(f.stripped, id)
	}
	return nil
}

type event struct {
	subject string
	payload any
}

type fakePub struct {
	mu     sync.Mutex
	events []event
	fail   bool
}

func (p *fakePub) Publish(_ context.Context, subject string, payload any) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.fail {
		return errors.New("down")
	}
	p.events = append(p.events, event{subject, payload})
	return nil
}

func (p *fakePub) take(subject string) []any {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []any
	for _, e := range p.events {
		if e.subject == subject {
			out = append(out, e.payload)
		}
	}
	return out
}

type rig struct {
	a   *Agent
	tg  *fakeTG
	pub *fakePub
	now time.Time
	cov bool
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{tg: &fakeTG{count: 1500}, pub: &fakePub{}, now: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), cov: true}
	r.a = r.agent("")
	return r
}

func (r *rig) agent(state string) *Agent {
	return New(Options{ID: "42", TG: r.tg, Pub: r.pub, Now: func() time.Time { return r.now },
		Sleep: func(context.Context, time.Duration) {}, StatePath: state,
		Covers: func(context.Context, int64) bool { return r.cov }})
}

func adminUpdate(chatType string, chat, from int64, post, del bool) tg.ChatMemberUpdated {
	return tg.ChatMemberUpdated{
		Chat: tg.Chat{ID: chat, Type: chatType, Title: "قناة", Username: "ch"}, From: tg.User{ID: from},
		OldChatMember: tg.ChatMember{Status: "left"},
		NewChatMember: tg.ChatMember{Status: "administrator", CanPostMessages: post, CanDeleteMessages: del, CanInviteUsers: true},
	}
}

func (r *rig) register(t *testing.T) {
	t.Helper()
	r.a.OnMyChatMember(adminUpdate("channel", -1001, 7, true, true))
}

func TestBecomingAdminOfAChannelRegistersItWithOwnerCountAndRights(t *testing.T) {
	r := newRig(t)
	r.register(t)
	evs := r.pub.take(publisherv1.SubjChatSeen)
	if len(evs) != 1 {
		t.Fatalf("events %v", evs)
	}
	e := evs[0].(publisherv1.ChatSeen)
	if e.Change != publisherv1.SeenAdded || e.Kind != publisherv1.KindChannel || e.AddedBy != 7 || e.Members != 1500 ||
		!e.CanPost || !e.CanDelete || e.Bot != "42" || e.BotKind != publisherv1.BotMember || e.ChatID != -1001 || e.Validate() != nil {
		t.Fatalf("event %+v", e)
	}
	if r.a.Bot() != "member/42" {
		t.Fatal(r.a.Bot())
	}
}

func TestGroupsAndPrivateChatsAreNeverRegisteredAsChannels(t *testing.T) {
	r := newRig(t)
	for _, typ := range []string{"group", "supergroup", "private"} {
		r.a.OnMyChatMember(adminUpdate(typ, -5, 7, true, true))
	}
	if len(r.pub.take(publisherv1.SubjChatSeen)) != 0 || len(r.a.Channels()) != 0 {
		t.Fatal("a non-channel was registered")
	}
	// And a post to a group id is refused: it is not in the registry.
	_, err := r.a.Post(context.Background(), postReq("k"))
	if err == nil {
		t.Fatal("posted somewhere unregistered")
	}
}

func TestRightsChangesAndRemovalAreReportedOnceAndOnlyWhenTheyChange(t *testing.T) {
	r := newRig(t)
	r.register(t)
	r.a.OnMyChatMember(adminUpdate("channel", -1001, 8, true, true)) // same rights
	r.a.OnMyChatMember(adminUpdate("channel", -1001, 8, false, true))
	gone := adminUpdate("channel", -1001, 8, false, false)
	gone.NewChatMember = tg.ChatMember{Status: "kicked"}
	r.a.OnMyChatMember(gone)
	r.a.OnMyChatMember(gone) // never registered again: nothing to say
	var got []string
	for _, e := range r.pub.take(publisherv1.SubjChatSeen) {
		got = append(got, e.(publisherv1.ChatSeen).Change)
	}
	if strings.Join(got, ",") != "added,rights,removed" {
		t.Fatalf("changes %v", got)
	}
	if e := r.pub.take(publisherv1.SubjChatSeen)[1].(publisherv1.ChatSeen); e.CanPost || e.AddedBy != 7 {
		t.Fatalf("rights event %+v (the owner stays the first adder)", e)
	}
}

func TestHourlySamplingPublishesCountsAndForgetsAChannelTheBotWasKickedFrom(t *testing.T) {
	r := newRig(t)
	r.register(t)
	r.tg.count = 1700
	r.a.Sample(context.Background())
	m := r.pub.take(publisherv1.SubjChatMembers)
	if len(m) != 1 || m[0].(publisherv1.ChatMembers).Members != 1700 || m[0].(publisherv1.ChatMembers).Validate() != nil {
		t.Fatalf("samples %v", m)
	}
	r.tg.countErr = []error{&tg.APIError{Code: 403, Description: "Forbidden: bot was kicked from the channel chat"}}
	r.a.Sample(context.Background())
	if len(r.a.Channels()) != 0 {
		t.Fatal("kicked channel still registered")
	}
	last := r.pub.take(publisherv1.SubjChatSeen)
	if last[len(last)-1].(publisherv1.ChatSeen).Change != publisherv1.SeenRemoved {
		t.Fatalf("%v", last)
	}
}

func TestATelegramRateLimitIsWaitedOutAndRetriedOnce(t *testing.T) {
	r := newRig(t)
	r.tg.countErr = []error{&tg.APIError{Code: 429, RetryAfter: 2 * time.Second}}
	r.register(t)
	e := r.pub.take(publisherv1.SubjChatSeen)[0].(publisherv1.ChatSeen)
	if e.Members != 1500 {
		t.Fatalf("members %d: the retry must succeed", e.Members)
	}
}

func postReq(key string) publisherv1.PostRequest {
	return publisherv1.PostRequest{
		Key: key, Campaign: 5, ChatID: -1001, Link: "https://t.me/+abc", Title: "T", Text: "hello world",
		Entities:  []sponsorv1.MessageEntity{{Type: "bold", Offset: 0, Length: 5}},
		ExpiresAt: time.Now().Add(time.Hour),
	}
}

func TestPostSendsTextEntitiesAndOneUrlButtonAndPublishesDone(t *testing.T) {
	r := newRig(t)
	r.register(t)
	rep, err := r.a.Post(context.Background(), postReq("k1"))
	if err != nil || rep.MessageID != 101 {
		t.Fatalf("%+v %v", rep, err)
	}
	s := r.tg.sends[0]
	btn := s.opts.ReplyMarkup.InlineKeyboard
	if s.kind != "text" || s.text != "hello world" || len(s.opts.CaptionEntities) != 1 || s.opts.CaptionEntities[0].Type != "bold" ||
		len(btn) != 1 || len(btn[0]) != 1 || btn[0][0].URL != "https://t.me/+abc" || btn[0][0].Text != DefaultButton {
		t.Fatalf("sent %+v", s)
	}
	d := r.pub.take(publisherv1.SubjPostDone)[0].(publisherv1.PostDone)
	if d.Campaign != 5 || d.MessageID != 101 || d.Removed || d.Validate() != nil {
		t.Fatalf("done %+v", d)
	}
}

func TestPostWithAPhotoSendsACaptionAndRefusesOneThatIsTooLong(t *testing.T) {
	r := newRig(t)
	r.register(t)
	q := postReq("k1")
	q.PhotoURL = "https://x.test/a.jpg"
	if _, err := r.a.Post(context.Background(), q); err != nil || r.tg.sends[0].kind != "photo" || r.tg.sends[0].file != q.PhotoURL {
		t.Fatalf("%v %+v", err, r.tg.sends)
	}
	q.Key, q.Text = "k2", strings.Repeat("ا", 1025)
	_, err := r.a.Post(context.Background(), q)
	var we *errorsv1.Error
	if !errors.As(err, &we) || we.Code != errorsv1.CodeInvalidArgument || len(r.tg.sends) != 1 {
		t.Fatalf("err %v sends %d", err, len(r.tg.sends))
	}
}

func TestPostWithTheSameKeyDoesNotSendTwiceAndAnswersTheSameMessage(t *testing.T) {
	r := newRig(t)
	r.register(t)
	a, _ := r.a.Post(context.Background(), postReq("same"))
	b, err := r.a.Post(context.Background(), postReq("same"))
	if err != nil || a.MessageID != b.MessageID || len(r.tg.sends) != 1 {
		t.Fatalf("%+v %+v %v sends=%d", a, b, err, len(r.tg.sends))
	}
}

func TestPostIsRefusedWithoutThePostRightAndTelegramFailuresAreMapped(t *testing.T) {
	r := newRig(t)
	r.a.OnMyChatMember(adminUpdate("channel", -1001, 7, false, true))
	_, err := r.a.Post(context.Background(), postReq("k"))
	var we *errorsv1.Error
	if !errors.As(err, &we) || we.Code != errorsv1.CodeFailedPrecondition {
		t.Fatalf("%v", err)
	}
	r.a.OnMyChatMember(adminUpdate("channel", -1001, 7, true, true))
	r.tg.sendErr = &tg.APIError{Code: 403, Description: "Forbidden: not enough rights"}
	_, err = r.a.Post(context.Background(), postReq("k2"))
	if !errors.As(err, &we) || we.Code != errorsv1.CodeFailedPrecondition {
		t.Fatalf("%v", err)
	}
	// A failed send leaves no key behind: the retry really sends.
	r.tg.sendErr = nil
	if _, err := r.a.Post(context.Background(), postReq("k2")); err != nil || len(r.tg.sends) != 1 {
		t.Fatalf("%v %d", err, len(r.tg.sends))
	}
}

func TestUnpostDeletesPublishesRemovedAndAGoneMessageStillCountsAsRemoved(t *testing.T) {
	r := newRig(t)
	r.register(t)
	rep, _ := r.a.Post(context.Background(), postReq("k"))
	u := publisherv1.UnpostRequest{Campaign: 5, ChatID: -1001, MessageID: rep.MessageID, Reason: "expired"}
	if res, err := r.a.Unpost(context.Background(), u); err != nil || !res.Removed || r.tg.deleted[0] != 101 {
		t.Fatalf("%+v %v", res, err)
	}
	r.tg.deleteErr = &tg.APIError{Code: 400, Description: "Bad Request: message to delete not found"}
	if res, err := r.a.Unpost(context.Background(), u); err != nil || !res.Removed {
		t.Fatalf("%+v %v", res, err)
	}
	done := r.pub.take(publisherv1.SubjPostDone)
	last := done[len(done)-1].(publisherv1.PostDone)
	if !last.Removed || last.Reason != "expired" {
		t.Fatalf("%+v", last)
	}
	// After unposting, the key is free: the same key posts again.
	if _, err := r.a.Post(context.Background(), postReq("k")); err != nil || len(r.tg.sends) != 2 {
		t.Fatalf("%v %d", err, len(r.tg.sends))
	}
}

func askReq(id string) publisherv1.AskRequest {
	return publisherv1.AskRequest{AskID: id, Campaign: 5, ChatID: -1001, Owner: 7, ChatTitle: "قناة", Title: "T", Text: "hello",
		ExpiresAt: time.Now().Add(publisherv1.AskTimeout)}
}

func press(r *rig, from int64, data string) {
	r.a.OnCallback(tg.CallbackQuery{ID: "cb", From: tg.User{ID: from}, Data: data})
}

func TestAskDMsAPreviewWithTwoButtonsAndTheOwnersYesIsPublished(t *testing.T) {
	r := newRig(t)
	rep, err := r.a.Ask(context.Background(), askReq("a1"))
	if err != nil || !rep.Delivered {
		t.Fatalf("%+v %v", rep, err)
	}
	s := r.tg.sends[0]
	row := s.opts.ReplyMarkup.InlineKeyboard[0]
	if s.chat != 7 || len(row) != 2 || row[0].Text != "بگذار" || row[1].Text != "نه" || !strings.Contains(s.text, "hello") {
		t.Fatalf("sent %+v", s)
	}
	// Asking again with the same id does not DM again.
	if rep, _ := r.a.Ask(context.Background(), askReq("a1")); !rep.Delivered || len(r.tg.sends) != 1 {
		t.Fatal("duplicate ask re-sent")
	}
	press(r, 99, row[0].CallbackData) // a stranger
	if len(r.pub.take(publisherv1.SubjAskAnswer)) != 0 {
		t.Fatal("a stranger answered")
	}
	press(r, 7, row[0].CallbackData)
	press(r, 7, row[0].CallbackData) // a second press does nothing
	ans := r.pub.take(publisherv1.SubjAskAnswer)
	if len(ans) != 1 || ans[0].(publisherv1.AskAnswer).Answer != publisherv1.AnswerYes || ans[0].(publisherv1.AskAnswer).Owner != 7 ||
		ans[0].(publisherv1.AskAnswer).Validate() != nil {
		t.Fatalf("answers %v", ans)
	}
	if len(r.tg.stripped) != 1 {
		t.Fatal("buttons were not removed")
	}
}

func TestAskNoIsPublishedAndAnOwnerWhoNeverStartedOrBlockedIsReported(t *testing.T) {
	r := newRig(t)
	if _, err := r.a.Ask(context.Background(), askReq("a1")); err != nil {
		t.Fatal(err)
	}
	press(r, 7, r.tg.sends[0].opts.ReplyMarkup.InlineKeyboard[0][1].CallbackData)
	if a := r.pub.take(publisherv1.SubjAskAnswer)[0].(publisherv1.AskAnswer); a.Answer != publisherv1.AnswerNo {
		t.Fatalf("%+v", a)
	}
	r.tg.sendErr = &tg.APIError{Code: 403, Description: "Forbidden: bot can't initiate conversation with a user"}
	if rep, err := r.a.Ask(context.Background(), askReq("a2")); err != nil || rep.Delivered || rep.Reason != publisherv1.ReasonNotStarted {
		t.Fatalf("%+v %v", rep, err)
	}
	r.tg.sendErr = &tg.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}
	if rep, _ := r.a.Ask(context.Background(), askReq("a3")); rep.Reason != publisherv1.ReasonBlocked {
		t.Fatalf("%+v", rep)
	}
}

func TestAnAskNobodyAnswersExpiresAfterTheTimeoutAndLateButtonsAreExpiredToo(t *testing.T) {
	r := newRig(t)
	_, _ = r.a.Ask(context.Background(), askReq("a1"))
	_, _ = r.a.Ask(context.Background(), askReq("a2"))
	r.now = r.now.Add(publisherv1.AskTimeout - time.Minute)
	r.a.Sweep(context.Background())
	if len(r.pub.take(publisherv1.SubjAskAnswer)) != 0 {
		t.Fatal("expired too early")
	}
	r.now = r.now.Add(2 * time.Minute)
	press(r, 7, r.tg.sends[1].opts.ReplyMarkup.InlineKeyboard[0][0].CallbackData) // late «بگذار» on a2
	r.a.Sweep(context.Background())
	got := map[string]string{}
	for _, e := range r.pub.take(publisherv1.SubjAskAnswer) {
		a := e.(publisherv1.AskAnswer)
		got[a.AskID] = a.Answer
	}
	if got["a1"] != publisherv1.AnswerExpired || got["a2"] != publisherv1.AnswerExpired || len(got) != 2 {
		t.Fatalf("answers %v", got)
	}
}

func TestAnAnswerThatCannotBePublishedKeepsTheAskSoTheOwnerCanPressAgain(t *testing.T) {
	r := newRig(t)
	_, _ = r.a.Ask(context.Background(), askReq("a1"))
	r.pub.fail = true
	press(r, 7, r.tg.sends[0].opts.ReplyMarkup.InlineKeyboard[0][0].CallbackData)
	r.pub.fail = false
	press(r, 7, r.tg.sends[0].opts.ReplyMarkup.InlineKeyboard[0][0].CallbackData)
	if len(r.pub.take(publisherv1.SubjAskAnswer)) != 1 {
		t.Fatal("the retry did not go through")
	}
}

func TestStartExplainsInPersianThatTheOwnerMustStartTheBot(t *testing.T) {
	r := newRig(t)
	r.a.OnMessage(tg.Message{Chat: tg.Chat{ID: 7, Type: "private"}, Text: "/start"})
	r.a.OnMessage(tg.Message{Chat: tg.Chat{ID: 7, Type: "private"}, Text: "hello"})
	r.a.OnMessage(tg.Message{Chat: tg.Chat{ID: -9, Type: "group"}, Text: "/start"})
	if len(r.tg.sends) != 1 || r.tg.sends[0].chat != 7 || r.tg.sends[0].text != StartText {
		t.Fatalf("sends %+v", r.tg.sends)
	}
}

func joinUpdate(link string, user tg.User, old, now string) tg.ChatMemberUpdated {
	u := tg.ChatMemberUpdated{Chat: tg.Chat{ID: -2002, Type: "channel"}, Date: 1_800_000_000,
		OldChatMember: tg.ChatMember{Status: old, User: user}, NewChatMember: tg.ChatMember{Status: now, User: user}}
	if link != "" {
		u.InviteLink = &tg.ChatInviteLink{Name: link, InviteLink: "https://t.me/+x"}
	}
	return u
}

func TestAJoinThroughAPublisherLinkIsReportedWithTheUsersFlags(t *testing.T) {
	r := newRig(t)
	u := tg.User{ID: 500, IsBot: false, Username: "ali", IsPremium: true}
	r.a.OnChatMember(joinUpdate(publisherv1.LinkName(5, -1001), u, "left", "member"))
	j := r.pub.take(publisherv1.SubjJoin)
	if len(j) != 1 {
		t.Fatalf("joins %v", j)
	}
	e := j[0].(publisherv1.Join)
	if e.Campaign != 5 || e.Chat != -1001 || e.AdvertiserChat != -2002 || e.User != 500 || e.Left || !e.HasUsername || !e.IsPremium || e.IsBot ||
		e.Bot != "42" || e.At.Unix() != 1_800_000_000 || e.Validate() != nil {
		t.Fatalf("join %+v", e)
	}
}

func TestJoinsThroughOtherLinksOrNoLinkAreNotReportedAndNeitherAreTheirLeaves(t *testing.T) {
	r := newRig(t)
	u := tg.User{ID: 500}
	r.a.OnChatMember(joinUpdate("my own link", u, "left", "member"))
	r.a.OnChatMember(joinUpdate("pub:bad", u, "left", "member"))
	r.a.OnChatMember(joinUpdate("", u, "left", "member"))
	r.a.OnChatMember(joinUpdate("", u, "member", "left"))
	if n := len(r.pub.take(publisherv1.SubjJoin)); n != 0 {
		t.Fatalf("%d events", n)
	}
}

func TestALeaveIsReportedOnlyForAUserThatWasAttributedAndOnlyOnce(t *testing.T) {
	r := newRig(t)
	in, other := tg.User{ID: 500}, tg.User{ID: 501}
	r.a.OnChatMember(joinUpdate(publisherv1.LinkName(5, -1001), in, "left", "member"))
	r.a.OnChatMember(joinUpdate("", other, "member", "left")) // never attributed
	r.a.OnChatMember(joinUpdate("", in, "member", "kicked"))
	r.a.OnChatMember(joinUpdate("", in, "member", "left")) // already gone from the store
	j := r.pub.take(publisherv1.SubjJoin)
	if len(j) != 2 {
		t.Fatalf("joins %v", j)
	}
	l := j[1].(publisherv1.Join)
	if !l.Left || l.User != 500 || l.Campaign != 5 || l.Validate() != nil {
		t.Fatalf("leave %+v", l)
	}
}

func TestARestrictedUserWhoLeftIsNotCountedAsInside(t *testing.T) {
	f := false
	if inChat(tg.ChatMember{Status: "restricted", IsMember: &f}) || !inChat(tg.ChatMember{Status: "restricted"}) || inChat(tg.ChatMember{Status: "kicked"}) {
		t.Fatal("inChat")
	}
}

func TestAttributionExpiresAfterItsTTL(t *testing.T) {
	r := newRig(t)
	u := tg.User{ID: 500}
	up := joinUpdate(publisherv1.LinkName(5, -1001), u, "left", "member")
	up.Date = r.now.Unix()
	r.a.OnChatMember(up)
	r.now = r.now.Add(AttrTTL + time.Hour)
	r.a.Sweep(context.Background())
	r.a.OnChatMember(joinUpdate("", u, "member", "left"))
	if n := len(r.pub.take(publisherv1.SubjJoin)); n != 1 {
		t.Fatalf("%d events", n)
	}
}

func TestInviteLinksAreMadeAndRevokedOnlyByABotThatMay(t *testing.T) {
	r := newRig(t)
	h := &Hub{}
	h.Add(r.a)
	exp := time.Now().Add(time.Hour)
	rep, err := h.CreateLink(context.Background(), memberv1.LinkCreateRequest{Caller: "ads", ChatID: -2002, Name: publisherv1.LinkName(5, -1001), ExpiresAt: exp})
	if err != nil || rep.URL != "https://t.me/+abc" || r.tg.links[0].Name != "pub:5:-1001" || !r.tg.links[0].ExpireAt.Equal(exp) {
		t.Fatalf("%+v %v %+v", rep, err, r.tg.links)
	}
	if _, err := h.RevokeLink(context.Background(), memberv1.LinkRevokeRequest{Caller: "ads", ChatID: -2002, URL: rep.URL}); err != nil || r.tg.revoked[0] != rep.URL {
		t.Fatalf("%v %v", err, r.tg.revoked)
	}
	r.cov = false
	var we *errorsv1.Error
	_, err = h.CreateLink(context.Background(), memberv1.LinkCreateRequest{Caller: "ads", ChatID: -2002, Name: "n"})
	if !errors.As(err, &we) || we.Code != errorsv1.CodeFailedPrecondition || len(r.tg.links) != 1 {
		t.Fatalf("%v", err)
	}
	_, err = h.CreateLink(context.Background(), memberv1.LinkCreateRequest{Caller: "ads", ChatID: -2002, Name: strings.Repeat("x", 40)})
	if !errors.As(err, &we) || we.Code != errorsv1.CodeInvalidArgument {
		t.Fatalf("%v", err)
	}
}

func TestStateSurvivesARestartChannelsPostKeysAsksAndAttribution(t *testing.T) {
	r := newRig(t)
	path := filepath.Join(t.TempDir(), "sub", "state.json")
	r.a = r.agent(path)
	r.register(t)
	_, _ = r.a.Post(context.Background(), postReq("k"))
	_, _ = r.a.Ask(context.Background(), askReq("a1"))
	r.a.OnChatMember(joinUpdate(publisherv1.LinkName(5, -1001), tg.User{ID: 500}, "left", "member"))
	r.a.save()

	again := r.agent(path)
	if len(again.Channels()) != 1 {
		t.Fatal("channel lost")
	}
	rep, err := again.Post(context.Background(), postReq("k"))
	if err != nil || rep.MessageID != 101 || len(r.tg.sends) != 2 { // post + ask DM only
		t.Fatalf("%+v %v sends=%d", rep, err, len(r.tg.sends))
	}
	press2 := func() {
		again.OnCallback(tg.CallbackQuery{ID: "c", From: tg.User{ID: 7}, Data: r.tg.sends[1].opts.ReplyMarkup.InlineKeyboard[0][0].CallbackData})
	}
	press2()
	again.OnChatMember(joinUpdate("", tg.User{ID: 500}, "member", "left"))
	if len(r.pub.take(publisherv1.SubjAskAnswer)) != 1 || len(r.pub.take(publisherv1.SubjJoin)) != 2 {
		t.Fatal("open ask or attribution lost across the restart")
	}
}

func (f *fakeTG) ApproveChatJoinRequest(_ context.Context, _, user int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.approveErr != nil {
		return f.approveErr
	}
	f.approved = append(f.approved, user)
	return nil
}

func (f *fakeTG) DeclineChatJoinRequest(_ context.Context, _, user int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.declined = append(f.declined, user)
	return nil
}
