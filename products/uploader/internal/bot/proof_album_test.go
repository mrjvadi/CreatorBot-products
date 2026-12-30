package bot_test

import (
	"context"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

func (r *rig) sendAlbum(from int64, group string, ids ...string) {
	for i, id := range ids {
		r.bot.Handle(context.Background(), tg.Update{Message: &tg.Message{
			MessageID: int64(100 + i), From: &tg.User{ID: from}, Chat: tg.Chat{ID: from, Type: "private"}, MediaGroupID: group,
			Photo: []tg.FileRef{{FileID: id, FileUniqueID: id + "-u", FileSize: 100}},
		}})
	}
}

func TestAnAlbumIsOneQuestionAboutAReceipt(t *testing.T) {
	r := paidRig(t, true)
	r.build(t, "vip")
	r.sellMonthly(t)
	r.say(owner, "/paywall vip any")
	r.tg.reset()
	r.say(user, "vip")
	r.press(user, button(r.tg.last(), "pay:p:"))
	r.press(user, button(r.tg.last(), "pay:m:"))
	*r.nowRef = time.Now().Add(20 * time.Minute)
	r.press(user, "u:m")

	r.tg.reset()
	r.sendAlbum(user, "album-1", "one", "two", "three")
	asked := 0
	for _, m := range r.tg.out {
		if m.kb != nil && button(m, "pay:ly:") != "" {
			asked++
		}
	}
	if asked != 1 || len(r.tg.out) != 1 {
		t.Fatalf("asked %d times in %d messages", asked, len(r.tg.out))
	}
}
