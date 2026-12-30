package poster

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	errorsv1 "github.com/mrjvadi/platform-contracts/errors/v1"
	posterv1 "github.com/mrjvadi/platform-contracts/poster/v1"
	"github.com/mrjvadi/platform-sdk-go/tg"
)

func TestARepeatedRequestPostsOnce(t *testing.T) {
	w := newWorld(t, 1)
	a, b := w.enroll("inst_a"), w.enroll("inst_b")
	first, err := w.s.Post(ctx, post(a, "job-1", channelA))
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.s.Post(ctx, post(a, "job-1", channelA))
	if err != nil || again.MessageID != first.MessageID || w.bots[0].count() != 1 {
		t.Fatalf("replay: %+v %v sends=%d", again, err, w.bots[0].count())
	}
	// The same id of another instance is its own request, refused on its own.
	if _, err := w.s.Post(ctx, post(b, "job-1", channelA)); reason(err) != posterv1.ReasonNotAdmin {
		t.Fatalf("other instance: %v", err)
	}
	// An answer that never came leaves the request unresolved, not repeated.
	w.bots[0].failSend = errors.New("connection reset")
	if _, err := w.s.Post(ctx, post(a, "job-2", channelA)); reason(err) != posterv1.ReasonUncertain {
		t.Fatalf("lost answer: %v", err)
	}
	w.bots[0].failSend = nil
	if _, err := w.s.Post(ctx, post(a, "job-2", channelA)); err == nil {
		t.Fatal("an unsure post was repeated")
	}
	if w.bots[0].count() != 1 {
		t.Fatalf("sends=%d", w.bots[0].count())
	}
}

func TestTooManyRequestsWaitsAsLongAsTelegramSaysAndLimitsEachCustomer(t *testing.T) {
	w := newWorld(t, 1)
	a := w.enroll("inst_a")
	w.bots[0].failSend = &tg.APIError{Code: 429, Description: "Too Many Requests", RetryAfter: 40 * time.Second}
	_, err := w.s.Post(ctx, post(a, "r1", channelA))
	var we *errorsv1.Error
	if !errors.As(err, &we) || reason(err) != posterv1.ReasonRateLimited || we.Details[posterv1.DetailRetryAfter] == "" {
		t.Fatalf("429: %v", err)
	}
	w.bots[0].failSend = nil
	if _, err := w.s.Post(ctx, post(a, "r1", channelA)); reason(err) != posterv1.ReasonRateLimited {
		t.Fatalf("paused: %v", err)
	}
	w.now = w.now.Add(time.Minute)
	if _, err := w.s.Post(ctx, post(a, "r1", channelA)); err != nil {
		t.Fatalf("after the pause the same request goes out: %v", err)
	}
	var limited bool
	for i := range instanceBurst + 1 {
		if _, err := w.s.Post(ctx, post(a, "burst-"+hex.EncodeToString([]byte{byte(i)}), channelA)); err != nil {
			limited = reason(err) == posterv1.ReasonRateLimited
			break
		}
	}
	if !limited {
		t.Fatal("no limit per customer")
	}
}

func TestOnlyItsOwnPostsAreChangedOrDeleted(t *testing.T) {
	w := newWorld(t, 1)
	a, b := w.enroll("inst_a"), w.enroll("inst_b")
	got, err := w.s.Post(ctx, post(a, "r1", channelA))
	if err != nil {
		t.Fatal(err)
	}
	msg := posterv1.MessageRequest{Auth: b, ChatID: channelA, MessageID: got.MessageID}
	// Even as an administrator of the same channel.
	w.bots[0].members[channelA][ownerB] = tg.ChatMember{Status: "creator"}
	if _, err := w.s.Delete(ctx, msg); reason(err) != posterv1.ReasonNotYours {
		t.Fatalf("delete: %v", err)
	}
	if _, err := w.s.Pin(ctx, msg); reason(err) != posterv1.ReasonNotYours {
		t.Fatalf("pin: %v", err)
	}
	edit := posterv1.EditRequest{Auth: b, ChatID: channelA, MessageID: got.MessageID, Content: posterv1.Content{Text: "mine now"}}
	if _, err := w.s.Edit(ctx, edit); reason(err) != posterv1.ReasonNotYours {
		t.Fatalf("edit: %v", err)
	}
	msg.Auth = a
	if _, err := w.s.Pin(ctx, msg); err != nil {
		t.Fatal(err)
	}
	edit.Auth = a
	if _, err := w.s.Edit(ctx, edit); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Delete(ctx, msg); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Delete(ctx, msg); reason(err) != posterv1.ReasonNotYours || len(w.bots[0].deleted) != 1 {
		t.Fatalf("second delete: %v %v", err, w.bots[0].deleted)
	}
}

func TestSendMeAsksForAStartThenDeliversToThatPersonOnly(t *testing.T) {
	w := newWorld(t, 1)
	a := w.enroll("inst_a")
	h := w.fleet.bots[0]
	req := posterv1.SendRequest{Auth: a, RequestID: "s1", Identity: w.identity("inst_a", ownerA), Content: emojiContent()}
	got, err := w.s.Send(ctx, req)
	if err != nil || got.Sent || codeOf(got.StartURL) == "" || w.bots[0].count() != 0 {
		t.Fatalf("not started: %+v %v", got, err)
	}
	// A stolen link is useless to anyone else.
	w.s.OnStart(ctx, h, startMsg(ownerB, "/start "+codeOf(got.StartURL)))
	if w.bots[0].count() != 1 || w.bots[0].last().text == emojiContent().Text {
		t.Fatalf("a stranger got the banner: %+v", w.bots[0].last())
	}
	w.s.OnStart(ctx, h, startMsg(ownerA, "/start "+codeOf(got.StartURL)))
	if last := w.bots[0].last(); last.chat != ownerA || last.text != emojiContent().Text {
		t.Fatalf("the person did not get it: %+v", last)
	}
	// Once.
	sends := w.bots[0].count()
	w.s.OnStart(ctx, h, startMsg(ownerA, "/start "+codeOf(got.StartURL)))
	if w.bots[0].count() != sends+1 || w.bots[0].last().text == emojiContent().Text {
		t.Fatal("a code worked twice")
	}
	// Now that they pressed Start, the next one goes straight out.
	req.RequestID = "s2"
	if got, err = w.s.Send(ctx, req); err != nil || !got.Sent || got.StartURL != "" {
		t.Fatalf("started: %+v %v", got, err)
	}
}

func TestAnExpiredStartLinkDeliversNothing(t *testing.T) {
	w := newWorld(t, 1)
	a := w.enroll("inst_a")
	got, err := w.s.Send(ctx, posterv1.SendRequest{Auth: a, RequestID: "s1", Identity: w.identity("inst_a", ownerA), Content: emojiContent()})
	if err != nil {
		t.Fatal(err)
	}
	w.now = w.now.Add(posterv1.CodeTTL + time.Second)
	w.s.OnStart(ctx, w.fleet.bots[0], startMsg(ownerA, "/start "+codeOf(got.StartURL)))
	if w.bots[0].count() != 1 || w.bots[0].last().text == emojiContent().Text {
		t.Fatalf("expired code delivered: %+v", w.bots[0].last())
	}
}

func TestAFileBelongsToTheInstanceThatSentItAndIsUploadedOnce(t *testing.T) {
	w := newWorld(t, 1)
	a, b := w.enroll("inst_a"), w.enroll("inst_b")
	data := make([]byte, posterv1.ChunkSize+10)
	sum := sha256.Sum256(data)
	md := posterv1.Media{ID: hex.EncodeToString(sum[:]), Kind: posterv1.KindPhoto}
	chunk := posterv1.MediaRequest{Auth: a, Media: md, Size: len(data), Data: data[:posterv1.ChunkSize]}
	if r, err := w.s.Media(ctx, chunk); err != nil || r.Complete {
		t.Fatalf("first chunk: %+v %v", r, err)
	}
	chunk.Seq, chunk.Data = 1, data[posterv1.ChunkSize:]
	if r, err := w.s.Media(ctx, chunk); err != nil || !r.Complete {
		t.Fatalf("second chunk: %+v %v", r, err)
	}
	p := post(a, "r1", channelA)
	p.Content.Media = &md
	for i, id := range []string{"r1", "r2"} {
		p.RequestID = id
		if _, err := w.s.Post(ctx, p); err != nil {
			t.Fatalf("post %d: %v", i, err)
		}
	}
	if w.bots[0].uploads != 1 || w.bots[0].fileSends != 1 {
		t.Fatalf("uploads=%d by id=%d", w.bots[0].uploads, w.bots[0].fileSends)
	}
	w.bots[0].members[channelA][ownerB] = tg.ChatMember{Status: "creator"}
	q := post(b, "r1", channelA)
	q.Content.Media = &md
	if _, err := w.s.Post(ctx, q); reason(err) != posterv1.ReasonMediaMissing {
		t.Fatalf("another instance used the file: %v", err)
	}
	bad := posterv1.MediaRequest{Auth: a, Media: posterv1.Media{ID: md.ID, Kind: posterv1.KindPhoto}, Size: 3, Data: []byte("abc")}
	bad.ID = hex.EncodeToString(make([]byte, 32))
	if _, err := w.s.Media(ctx, bad); errorsv1.CodeOf(err) != errorsv1.CodeInvalidArgument {
		t.Fatalf("a file that does not match its id: %v", err)
	}
}

func TestTheOperatorsProbeSaysWhatItCouldNotCheck(t *testing.T) {
	w := newWorld(t, 1)
	h := w.fleet.bots[0]
	groups, channels := w.s.Probe(ctx, h, ownerA)
	if groups != "needs_start" || channels != "needs_channel" {
		t.Fatalf("%q %q", groups, channels)
	}
	w.s.OnStart(ctx, h, startMsg(ownerA, "/start"))
	w.s.OnMyChatMember(ctx, h.ID, update(channelA, "channel", "administrator", ownerA))
	w.bots[0].dropText["channel"] = true
	if groups, channels = w.s.Probe(ctx, h, ownerA); groups != "" || channels != "" {
		t.Fatalf("%q %q", groups, channels)
	}
	// The test message does not stay in the channel.
	if len(w.bots[0].deleted) == 0 {
		t.Fatal("the test message was left behind")
	}
	caps, err := w.db.Caps(ctx)
	if err != nil || caps[h.ID]["channels"].Value != "no" || caps[h.ID]["groups"].Value != "yes" || caps[h.ID]["channels_icon"].Value != "yes" {
		t.Fatalf("caps=%+v %v", caps, err)
	}
	// Never in a channel the operator does not administer.
	before := w.bots[0].count()
	if _, channels = w.s.Probe(ctx, h, ownerB); channels != "needs_channel" || w.bots[0].count() != before {
		t.Fatalf("%q", channels)
	}
}
