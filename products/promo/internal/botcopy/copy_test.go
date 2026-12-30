package botcopy

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mrjvadi/platform-sdk-go/tg"

	kitcopy "github.com/mrjvadi/products/kit/botcopy"
	"github.com/mrjvadi/products/kit/bottext"
	kitlang "github.com/mrjvadi/products/kit/lang"
)

type outbox struct {
	texts []string
	// refuse answers the first send as Telegram answers a message it cannot take.
	refuse bool
}

func (o *outbox) SendMessage(_ context.Context, _ int64, text string, kb *tg.InlineKeyboardMarkup) (tg.Message, error) {
	o.texts = append(o.texts, text)
	if o.refuse && len(o.texts) == 1 {
		return tg.Message{}, &tg.APIError{Method: "sendMessage", Code: 400, Description: "Bad Request: can't parse entities"}
	}
	if kb != nil {
		panic("a notice has no buttons")
	}
	return tg.Message{}, nil
}

func TestNoScreenHasButtons(t *testing.T) {
	for _, s := range Registry().Screens {
		if len(s.Rows) != 0 {
			t.Errorf("%s declares buttons the bot does not send", s.ID)
		}
	}
}

// A notice is written in the language of whoever it goes to, numbers and times
// included.
func TestANoticeIsInTheReadersLanguage(t *testing.T) {
	speech, err := NewLang(context.Background(), NoSettings{}, kitlang.BotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := New(nil, Options{Lang: speech, LangOf: func(_ context.Context, chat int64) string {
		if chat == 2 {
			return "en"
		}
		return "fa"
	}})
	if err != nil {
		t.Fatal(err)
	}
	out := &outbox{}
	n := c.Notifier(out, slog.Default())
	at := time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)
	for chat, want := range map[int64][]string{1: {"18:30", "10 دقیقه"}, 2: {"18:30", "Minutes left: 10"}} {
		n.Notify(context.Background(), chat, Reminder("Sale", "News", at, 10))
		got := strings.ReplaceAll(out.texts[len(out.texts)-1], "\u2060", "")
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("chat %d: %q lacks %q", chat, got, w)
			}
		}
	}
	n.Notify(context.Background(), 2, Channels{}.Lost("News", "removed"))
	if got := out.texts[len(out.texts)-1]; !strings.Contains(got, "removed from this channel") {
		t.Error(got)
	}
}

// A title that looks like a placeholder, a service key or markup stays text.
func TestANoticeInsertsEachValueOnce(t *testing.T) {
	out := &outbox{}
	n := Defaults().Notifier(out, slog.Default())
	for _, title := range []string{"{balance}", "{{currency.btc}}", "{reason}", "<a href=\"x\">&</a>"} {
		n.Notify(context.Background(), 1, Channels{}.Lost(title, "removed"))
		got := strings.ReplaceAll(out.texts[len(out.texts)-1], "\u2060", "")
		if strings.Contains(got, "<a ") || !strings.Contains(got, strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(title)) {
			t.Errorf("%q: %q", title, got)
		}
	}
}

func TestARefusedOwnerTextIsSentAsTheDefault(t *testing.T) {
	store := bottext.NewMemStore(time.Now)
	mine := "<b>{channel}</b>"
	if _, err := store.Save(context.Background(), 1, 0, map[string]bottext.Override{kitcopy.KeyRecovered: {Value: &mine}}); err != nil {
		t.Fatal(err)
	}
	speech, err := NewLang(context.Background(), NoSettings{}, kitlang.BotOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := kitcopy.New(Registry(), store, Options{Lang: speech})
	if err != nil {
		t.Fatal(err)
	}
	out := &outbox{refuse: true}
	c.Notifier(out, slog.Default()).Notify(context.Background(), 1, Channels{}.Recovered("News"))
	if len(out.texts) != 2 || out.texts[0] != "<b>News</b>" || !strings.Contains(out.texts[1], "دسترسی برگشت") {
		t.Fatal(out.texts)
	}
}
