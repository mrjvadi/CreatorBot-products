package bot_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"

	"github.com/mrjvadi/products/uploader/internal/admin"
	"github.com/mrjvadi/products/uploader/internal/postimport"
)

func TestForwardedPostsNameTheRange(t *testing.T) {
	r := intakeSetup(t)
	r.tg.posts[1], r.tg.posts[2] = doc("A", "a.mkv"), doc("B", "b.mkv")
	forward := func(id int64, chat tg.Chat) {
		r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
			MessageID: 40 + id, From: &tg.User{ID: owner}, Chat: tg.Chat{ID: owner, Type: "private"},
			Document:      &tg.FileRef{FileID: "F", FileUniqueID: "f"},
			ForwardOrigin: &tg.ForwardOrigin{Type: "channel", Chat: &chat, MessageID: id},
		}})
	}
	r.press(owner, "im:new")
	forward(1, r.tg.chat)
	forward(2, tg.Chat{ID: -100555, Type: "channel"})
	if !strings.Contains(r.tg.last().text, "کانال دیگری") {
		t.Fatalf("another channel: %s", r.tg.last().text)
	}
	forward(2, r.tg.chat)
	r.press(owner, "im:each")
	r.drive(t)
	if got := sorted(r.codes(t)); !slices.Equal(got, []string{"A", "B"}) {
		t.Fatalf("codes: %v", got)
	}
}

func TestARangeThatIsBackwardsOrTooLongIsRefused(t *testing.T) {
	r := intakeSetup(t)
	for _, last := range []string{"5", "400"} {
		r.say(owner, "/import https://t.me/filmkhane/10 https://t.me/filmkhane/"+last)
		r.press(owner, "im:each")
		if _, err := r.st.LatestImport(context.Background()); err == nil {
			t.Fatalf("10..%s was accepted", last)
		}
		r.say(owner, "/cancel")
	}
}

func TestLosingThePermissionStopsTheJob(t *testing.T) {
	r := intakeSetup(t)
	ctx := context.Background()
	r.tg.posts[1], r.tg.posts[2] = doc("A", "a.mkv"), doc("B", "b.mkv")
	r.tg.members[channel][55] = "administrator"
	if err := r.st.SaveAdmin(ctx, admin.Admin{TelegramID: 55, Perms: admin.Perms{ManageCodes: true}}, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.CreateImport(ctx, postimport.Job{UserID: 55, Source: chanName, First: 1, Last: 2, Mode: postimport.ModeEach}); err != nil {
		t.Fatal(err)
	}
	r.tick()
	r.tick()
	if err := r.st.RemoveAdmin(ctx, 55); err != nil {
		t.Fatal(err)
	}
	r.drive(t)
	if state, _, _, _, _, reason := r.job(t); state != "failed" || reason != "no_permission" || len(r.codes(t)) != 0 {
		t.Fatalf("%s %s %v", state, reason, r.codes(t))
	}
}
