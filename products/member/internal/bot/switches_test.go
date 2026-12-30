package bot_test

import (
	"context"
	"strconv"
	"strings"
	"testing"

	"github.com/mrjvadi/platform-sdk-go/tg"
)

func (r *rig) off(t *testing.T, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if err := r.st.SetSetting(context.Background(), "feature."+k, "0"); err != nil {
			t.Fatal(err)
		}
	}
}

func (r *rig) sentTexts() []string {
	r.tg.mu.Lock()
	defer r.tg.mu.Unlock()
	var out []string
	for _, s := range r.tg.out {
		out = append(out, s.text)
	}
	return out
}

func TestSwitchedOffPartsOfTheBotsOwnScreens(t *testing.T) {
	r := setup(t, "")
	ctx := context.Background()
	r.off(t, "stranger_reply")
	r.b.Handle(ctx, msg(555, "/start"))
	r.b.Handle(ctx, press(555, "h"))
	if got := r.sentTexts(); len(got) != 0 {
		t.Fatal("a stranger was answered", got)
	}
	r.off(t, "help", "bot")
	r.b.Handle(ctx, msg(owner, "/help"))
	r.b.Handle(ctx, msg(owner, "/start"))
	got := r.sentTexts()
	if len(got) != 2 || !strings.Contains(got[0], "خاموش") || !strings.Contains(got[1], "متوقف") {
		t.Fatal(got)
	}
}

func TestWithAcceptingOffTheChannelHasNoToggle(t *testing.T) {
	r := setup(t, "")
	r.off(t, "accept_requests")
	ctx := context.Background()
	before, err := r.st.Channel(ctx, chat)
	if err != nil {
		t.Fatal(err)
	}
	r.b.Handle(ctx, press(owner, "c:"+strconv.FormatInt(chat, 10)))
	r.b.Handle(ctx, press(owner, "t:"+strconv.FormatInt(chat, 10)))
	after, err := r.st.Channel(ctx, chat)
	if err != nil || after.AcceptRequests != before.AcceptRequests {
		t.Fatal("an old button changed the channel", err)
	}
	var kb []tg.InlineKeyboardButton
	for _, row := range r.tg.last().kb.InlineKeyboard {
		kb = append(kb, row...)
	}
	for _, b := range kb {
		if strings.HasPrefix(b.CallbackData, "t:") {
			t.Fatal("the toggle is still there")
		}
	}
}
