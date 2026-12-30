package poster

import (
	"context"
	"testing"

	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

var ctx = context.Background()

func post(a posterv1.Auth, id string, chat int64) posterv1.PostRequest {
	return posterv1.PostRequest{Auth: a, RequestID: id, ChatID: chat, Content: emojiContent()}
}

func TestWithoutAPosterBotOrWithTheSwitchOffTheFeatureDoesNotExist(t *testing.T) {
	w := newWorld(t, 1)
	a := w.enroll("inst_a")
	bots := w.fleet.bots
	w.fleet.bots = nil
	if r, err := w.s.Status(ctx, posterv1.StatusRequest{Auth: a}); err != nil || r.Available {
		t.Fatalf("no poster: %+v %v", r, err)
	}
	if _, err := w.s.Post(ctx, post(a, "r1", channelA)); reason(err) != posterv1.ReasonOff {
		t.Fatalf("post with no poster: %v", err)
	}
	w.fleet.bots = bots
	if err := w.db.SetPosterOn(ctx, 1, false, w.now); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Enroll(ctx, posterv1.EnrollRequest{Instance: "inst_a", Identity: w.identity("inst_a", 1)}); reason(err) != posterv1.ReasonOff {
		t.Fatalf("enroll while off: %v", err)
	}
	if err := w.db.SetPosterOn(ctx, 1, true, w.now); err != nil {
		t.Fatal(err)
	}
	if r, err := w.s.Status(ctx, posterv1.StatusRequest{Auth: a}); err != nil || !r.Available {
		t.Fatalf("on again: %+v %v", r, err)
	}
}

func TestAKeyIsGivenOnlyAgainstThePanelsSignatureForThatInstance(t *testing.T) {
	w := newWorld(t, 1)
	_, err := w.s.Enroll(ctx, posterv1.EnrollRequest{Instance: "inst_a", Identity: w.identity("inst_b", 1)})
	if reason(err) != posterv1.ReasonBadIdentity {
		t.Fatalf("another instance's signature: %v", err)
	}
	a, b := w.enroll("inst_a"), w.enroll("inst_b")
	// One instance's key opens no other instance.
	if _, err := w.s.Status(ctx, posterv1.StatusRequest{Auth: posterv1.Auth{Instance: a.Instance, Key: b.Key}}); reason(err) != posterv1.ReasonBadKey {
		t.Fatalf("foreign key: %v", err)
	}
	old := a
	w.enroll("inst_a")
	if _, err := w.s.Status(ctx, posterv1.StatusRequest{Auth: old}); reason(err) != posterv1.ReasonBadKey {
		t.Fatalf("replaced key: %v", err)
	}
}

func TestOnlyAChatTheOwnerAdministersIsPostedInto(t *testing.T) {
	w := newWorld(t, 1)
	a, b := w.enroll("inst_a"), w.enroll("inst_b")
	// ownerB is nobody in channelA.
	if _, err := w.s.Post(ctx, post(b, "r1", channelA)); reason(err) != posterv1.ReasonNotAdmin {
		t.Fatalf("stranger: %v", err)
	}
	// A channel administrator who may not post is refused too.
	w.bots[0].members[channelA][ownerA] = tg.ChatMember{Status: "administrator"}
	if _, err := w.s.Post(ctx, post(a, "r2", channelA)); reason(err) != posterv1.ReasonNotAdmin {
		t.Fatalf("no posting right: %v", err)
	}
	// A plain member of a group is refused.
	w.bots[0].members[groupA][ownerA] = tg.ChatMember{Status: "member"}
	if _, err := w.s.Post(ctx, post(a, "r3", groupA)); reason(err) != posterv1.ReasonNotAdmin {
		t.Fatalf("member: %v", err)
	}
	if w.bots[0].count() != 0 {
		t.Fatal("something was sent")
	}
	w.creator.stopped["inst_a"] = true
	if _, err := w.s.Post(ctx, post(a, "r4", channelA)); reason(err) != posterv1.ReasonNotRunning {
		t.Fatalf("stopped instance: %v", err)
	}
}

func TestAHelperRemovedFromAChatPostsThereNoMore(t *testing.T) {
	w := newWorld(t, 1)
	a := w.enroll("inst_a")
	id := w.fleet.bots[0].ID
	w.s.OnMyChatMember(ctx, id, update(channelA, "channel", "administrator", ownerA))
	chats, err := w.s.Chats(ctx, posterv1.ChatsRequest{Auth: a})
	if err != nil || len(chats.Chats) != 1 || chats.Chats[0].Helpers[0] != "helper1" {
		t.Fatalf("chats=%+v err=%v", chats, err)
	}
	w.s.OnMyChatMember(ctx, id, update(channelA, "channel", "left", ownerA))
	delete(w.bots[0].members[channelA], id)
	if chats, err = w.s.Chats(ctx, posterv1.ChatsRequest{Auth: a}); err != nil || len(chats.Chats) != 0 {
		t.Fatalf("chats=%+v err=%v", chats, err)
	}
	if _, err := w.s.Post(ctx, post(a, "r1", channelA)); reason(err) != posterv1.ReasonNotInChat {
		t.Fatalf("removed: %v", err)
	}
	st, err := w.s.Standing(ctx, posterv1.StandingRequest{Auth: a, ChatID: channelA})
	if err != nil || len(st.Helpers) != 0 || st.OwnerAdmin {
		t.Fatalf("standing=%+v err=%v", st, err)
	}
}

func TestAnotherOwnerSeesNoneOfTheChats(t *testing.T) {
	w := newWorld(t, 1)
	a, b := w.enroll("inst_a"), w.enroll("inst_b")
	w.s.OnMyChatMember(ctx, w.fleet.bots[0].ID, update(channelA, "channel", "administrator", ownerA))
	if c, err := w.s.Chats(ctx, posterv1.ChatsRequest{Auth: b}); err != nil || len(c.Chats) != 0 {
		t.Fatalf("b sees %+v %v", c, err)
	}
	if c, err := w.s.Chats(ctx, posterv1.ChatsRequest{Auth: a}); err != nil || len(c.Chats) != 1 {
		t.Fatalf("a sees %+v %v", c, err)
	}
}

func TestTheLeastLoadedHelperIsChosenAndOneFoundUnableIsNotOfferedForEmoji(t *testing.T) {
	w := newWorld(t, 3)
	a := w.enroll("inst_a")
	// helper1 is in two chats, helper2 in one, helper3 in none.
	w.s.OnMyChatMember(ctx, w.fleet.bots[0].ID, update(channelA, "channel", "administrator", ownerA))
	w.s.OnMyChatMember(ctx, w.fleet.bots[0].ID, update(groupA, "supergroup", "administrator", ownerA))
	w.s.OnMyChatMember(ctx, w.fleet.bots[1].ID, update(groupA, "supergroup", "administrator", ownerA))
	req := posterv1.SuggestRequest{Auth: a, Target: posterv1.Channel, CustomEmoji: true}
	got, err := w.s.Suggest(ctx, req)
	if err != nil || len(got.Helpers) != 3 || got.Helpers[0].Username != "helper3" || got.Helpers[2].Username != "helper1" {
		t.Fatalf("by load: %+v %v", got, err)
	}
	if got.Helpers[0].Capability != posterv1.Unknown || got.Helpers[0].AddURL != "https://t.me/helper3?startchannel&admin=post_messages+edit_messages+delete_messages" {
		t.Fatalf("unknown and least rights: %+v", got.Helpers[0])
	}
	if err := w.db.SaveCap(ctx, w.fleet.bots[2].ID, "channels", "no", w.now); err != nil {
		t.Fatal(err)
	}
	if err := w.db.SaveCap(ctx, w.fleet.bots[0].ID, "channels", "yes", w.now); err != nil {
		t.Fatal(err)
	}
	got, err = w.s.Suggest(ctx, req)
	if err != nil || len(got.Helpers) != 2 || got.Helpers[0].Username != "helper1" || got.Helpers[1].Username != "helper2" {
		t.Fatalf("able first, unable left out: %+v %v", got, err)
	}
	req.CustomEmoji = false
	if got, err = w.s.Suggest(ctx, req); err != nil || len(got.Helpers) != 3 {
		t.Fatalf("without emoji all are offered: %+v %v", got, err)
	}
}

func TestWhatSurvivedIsReportedAndRememberedForTextAndIconApart(t *testing.T) {
	w := newWorld(t, 1)
	a := w.enroll("inst_a")
	w.bots[0].dropText["channel"], w.bots[0].dropIcon["channel"] = true, true
	got, err := w.s.Post(ctx, post(a, "r1", channelA))
	if err != nil || got.Emoji != posterv1.EmojiDropped || got.Icon != posterv1.EmojiDropped {
		t.Fatalf("channel: %+v %v", got, err)
	}
	w.bots[0].dropIcon["supergroup"] = true
	got, err = w.s.Post(ctx, post(a, "r2", groupA))
	if err != nil || got.Emoji != posterv1.EmojiKept || got.Icon != posterv1.EmojiDropped {
		t.Fatalf("group: %+v %v", got, err)
	}
	caps, err := w.db.Caps(ctx)
	if err != nil {
		t.Fatal(err)
	}
	c := caps[w.fleet.bots[0].ID]
	for scope, want := range map[string]string{"channels": "no", "channels_icon": "no", "groups": "yes", "groups_icon": "no"} {
		if c[scope].Value != want {
			t.Errorf("%s = %q, want %q", scope, c[scope].Value, want)
		}
	}
}
